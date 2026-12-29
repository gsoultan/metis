package impl

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/auth"
	"github.com/gsoultan/metis/internal/pkg/peopletoken"
	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/repositories"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

const (
	// maxInboxApps bounds the live keys one organization holds: one per app,
	// with a second while one is being rotated.
	maxInboxApps = 100
	// maxInboxAppUnits bounds the units one app is limited to.
	maxInboxAppUnits = 50
	// maxActAs is the longest person reference an app may send.
	maxActAs = 320
	// inboxAppPrefixLen is how much of a key is kept to tell it apart in a
	// list: the marker and eight characters.
	inboxAppPrefixLen = len(peopletoken.InboxAppPrefix) + 8
)

var errInboxAppsUnavailable = apierr.Invalidf("inbox apps are not available on this server")

// inboxApps is what the People sign-in needs to take inbox app keys: where
// they are kept, and the directory to find the people they act for.
type inboxApps struct {
	keys repocontracts.InboxAppRepository
	repo repositories.Repository
}

// WithInboxApps lets organizations give third-party apps keys, kept in keys,
// and accepts those keys on the People routes for the person each call names.
func WithInboxApps(keys repocontracts.InboxAppRepository, repo repositories.Repository) PeopleSignInOption {
	return func(s *peopleSignInService) { s.inboxApps = &inboxApps{keys: keys, repo: repo} }
}

// authenticateApp signs in the person an inbox app's call names, as the
// directory has them now, and only if the app may act for them.
//
// A key that is unknown, revoked or expired proves nothing: 401. A good key
// naming nobody, somebody deactivated, or somebody outside the app's units is
// refused with the reason, 403, so the app's owner can tell what to fix. Each
// is answered before anything about the person is read beyond whether they
// exist in the organization: the app learns no more than its key allows.
func (s *peopleSignInService) authenticateApp(ctx context.Context, token string) (entities.Person, error) {
	if s.inboxApps == nil {
		return entities.Person{}, fmt.Errorf("%w: inbox app keys are not accepted here", auth.ErrUnauthorized)
	}
	app, err := s.inboxApps.keys.GetByHash(ctx, hashPersonAPIKey(token))
	if errors.Is(err, apierr.ErrNotFound) {
		return entities.Person{}, fmt.Errorf("%w: no such inbox app key, or it was revoked", auth.ErrUnauthorized)
	}
	if err != nil {
		return entities.Person{}, fmt.Errorf("authenticate an inbox app: %w", err)
	}
	now := s.now()
	if !app.Live(now) {
		return entities.Person{}, fmt.Errorf("%w: this inbox app key has expired", auth.ErrUnauthorized)
	}
	if app.LastUsedAt == nil || now.Sub(*app.LastUsedAt) >= keyUseGranularity {
		if err := s.inboxApps.keys.MarkUsed(ctx, app.ID, now); err != nil {
			log.Warn().Err(err).Str("app_id", app.ID.String()).Msg("could not record an inbox app's use")
		}
	}

	participant, err := s.inboxApps.actingFor(ctx, app, entities.ActAsFrom(ctx))
	if err != nil {
		return entities.Person{}, err
	}
	person := entities.PersonFrom(participant)
	person.ViaApp = &entities.ActingApp{ID: app.ID, Name: app.Name, CanClaim: app.CanClaim, CanComplete: app.CanComplete}
	return person, nil
}

// actingFor is the person who names, if the app may act for them.
func (a *inboxApps) actingFor(ctx context.Context, app entities.InboxApp, who string) (entities.WorkflowUser, error) {
	who = strings.TrimSpace(who)
	if who == "" {
		return entities.WorkflowUser{}, apierr.Forbiddenf("name the person this call acts for in the %s header: their person id, username or email", peopletoken.ActAsHeader)
	}
	if utf8.RuneCountInString(who) > maxActAs {
		return entities.WorkflowUser{}, apierr.Forbiddenf("the %s header is longer than %d characters", peopletoken.ActAsHeader, maxActAs)
	}
	system := entities.WithSystemContext(ctx)
	projects, err := a.repo.Project().ListByOrganization(system, app.OrganizationID)
	if err != nil {
		return entities.WorkflowUser{}, fmt.Errorf("read the organization's projects: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, uuid.UUID(p.ID))
	}
	found, err := a.keys.FindPeople(system, app.OrganizationID, ids, who)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	switch len(found) {
	case 0:
		return entities.WorkflowUser{}, apierr.Forbiddenf("there is nobody in this organization called %q", who)
	case 1:
	default:
		return entities.WorkflowUser{}, apierr.Forbiddenf("more than one person in this organization is called %q; name them by their person id", who)
	}
	participant, err := a.repo.PeopleDirectory().Participant(system, found[0])
	if errors.Is(err, apierr.ErrNotFound) {
		return entities.WorkflowUser{}, apierr.Forbiddenf("there is nobody in this organization called %q", who)
	}
	if err != nil {
		return entities.WorkflowUser{}, fmt.Errorf("read the person %q: %w", who, err)
	}
	if !participant.Active {
		return entities.WorkflowUser{}, apierr.Forbiddenf("%s is deactivated", who)
	}
	if participant.Project == nil {
		return entities.WorkflowUser{}, apierr.Forbiddenf("%s has no project to work in", who)
	}
	if app.AllPeople {
		return participant, nil
	}
	in, err := a.inUnits(system, app, participant)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	if !in {
		return entities.WorkflowUser{}, apierr.Forbiddenf("%s is not in any unit this app may act for (%s)", who, strings.Join(app.Units, ", "))
	}
	return participant, nil
}

// inUnits reports whether the person is in one of the app's units, or, when
// the app takes them, a unit inside one. An app limited to no units reaches
// nobody: absent constraint means deny.
func (a *inboxApps) inUnits(ctx context.Context, app entities.InboxApp, person entities.WorkflowUser) (bool, error) {
	if len(app.Units) == 0 {
		return false, nil
	}
	groups, err := a.repo.PeopleDirectory().GroupsOf(ctx, person.ID, person.Project.ID)
	if err != nil {
		return false, fmt.Errorf("read the units of %s: %w", person.Username, err)
	}
	if len(groups) == 0 {
		return false, nil
	}
	named := func(name string) bool {
		for _, u := range app.Units {
			if strings.EqualFold(u, name) {
				return true
			}
		}
		return false
	}
	if !app.IncludeInside {
		for _, g := range groups {
			if named(g.Name) {
				return true, nil
			}
		}
		return false, nil
	}
	tree, err := a.repo.PeopleDirectory().GroupTree(ctx, person.Project.ID)
	if err != nil {
		return false, fmt.Errorf("read the organization's units: %w", err)
	}
	allowed := unitsInside(tree, named)
	for _, g := range groups {
		if allowed[g.ID] {
			return true, nil
		}
	}
	return false, nil
}

// unitsInside is every unit named, and every unit inside one of them, by id.
// The tree is the organization's, where loops are refused when made; a visit
// list keeps one that got in anyway from running for ever.
func unitsInside(tree []entities.GroupNode, named func(string) bool) map[uuid.UUID]bool {
	children := make(map[uuid.UUID][]uuid.UUID, len(tree))
	allowed := map[uuid.UUID]bool{}
	var queue []uuid.UUID
	for _, n := range tree {
		if n.ParentID != nil {
			children[*n.ParentID] = append(children[*n.ParentID], n.ID)
		}
		if named(n.Name) {
			allowed[n.ID] = true
			queue = append(queue, n.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, child := range children[id] {
			if !allowed[child] {
				allowed[child] = true
				queue = append(queue, child)
			}
		}
	}
	return allowed
}

// CreateInboxApp makes an app's key, for an administrator of the
// organization, and returns it this once.
func (s *peopleSignInService) CreateInboxApp(ctx context.Context, organizationID uuid.UUID, actor string, draft servicecontracts.InboxAppDraft) (entities.InboxApp, string, error) {
	if s.inboxApps == nil {
		return entities.InboxApp{}, "", errInboxAppsUnavailable
	}
	app, err := s.checkDraft(ctx, organizationID, draft)
	if err != nil {
		return entities.InboxApp{}, "", err
	}
	return s.makeInboxApp(ctx, organizationID, actor, app)
}

// checkDraft refuses an app that could not work, or that would make the
// organization hold more keys than it may.
func (s *peopleSignInService) checkDraft(ctx context.Context, organizationID uuid.UUID, draft servicecontracts.InboxAppDraft) (entities.InboxApp, error) {
	if organizationID == uuid.Nil {
		return entities.InboxApp{}, apierr.Invalidf("an organization is required")
	}
	name := strings.TrimSpace(draft.Name)
	if name == "" || utf8.RuneCountInString(name) > maxPersonAPIKeyName {
		return entities.InboxApp{}, apierr.Invalidf("an inbox app needs a name of 1 to %d characters, saying which app uses it", maxPersonAPIKeyName)
	}
	units := distinctUnits(draft.Units)
	if !draft.AllPeople && len(units) == 0 {
		return entities.InboxApp{}, apierr.Invalidf("say which units the app may act for, or let it act for everyone in the organization")
	}
	if draft.AllPeople {
		units = nil
	}
	if len(units) > maxInboxAppUnits {
		return entities.InboxApp{}, apierr.Invalidf("an inbox app can be limited to at most %d units", maxInboxAppUnits)
	}
	if draft.ExpiresAt != nil && !draft.ExpiresAt.After(s.now()) {
		return entities.InboxApp{}, apierr.Invalidf("the expiry is in the past; choose a later date, or none")
	}
	held, err := s.inboxApps.keys.ListByOrganization(ctx, organizationID)
	if err != nil {
		return entities.InboxApp{}, err
	}
	live := 0
	for _, a := range held {
		if a.Live(s.now()) {
			live++
		}
	}
	if live >= maxInboxApps {
		return entities.InboxApp{}, apierr.Invalidf("this organization has %d inbox app keys, the most it may hold; revoke one first", maxInboxApps)
	}
	return entities.InboxApp{
		Name: name, AllPeople: draft.AllPeople, Units: units, IncludeInside: draft.IncludeInside && !draft.AllPeople,
		CanClaim: draft.CanClaim, CanComplete: draft.CanComplete, ExpiresAt: draft.ExpiresAt,
	}, nil
}

func (s *peopleSignInService) makeInboxApp(ctx context.Context, organizationID uuid.UUID, actor string, app entities.InboxApp) (entities.InboxApp, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return entities.InboxApp{}, "", fmt.Errorf("could not make a key: %w", err)
	}
	token := peopletoken.InboxAppPrefix + base64.RawURLEncoding.EncodeToString(raw)
	app.ID = uuid.Must(uuid.NewV7())
	app.OrganizationID = organizationID
	app.Prefix = token[:inboxAppPrefixLen]
	app.CreatedBy = actor
	app.CreatedAt = s.now().UTC()
	if err := s.inboxApps.keys.Create(ctx, app, hashPersonAPIKey(token)); err != nil {
		return entities.InboxApp{}, "", err
	}
	return app, token, nil
}

// ListInboxApps returns the organization's apps, never their keys.
func (s *peopleSignInService) ListInboxApps(ctx context.Context, organizationID uuid.UUID) ([]entities.InboxApp, error) {
	if s.inboxApps == nil {
		return nil, errInboxAppsUnavailable
	}
	return s.inboxApps.keys.ListByOrganization(ctx, organizationID)
}

// RotateInboxApp makes a second key for an app with its settings, so the app
// can move to it before the first is revoked.
func (s *peopleSignInService) RotateInboxApp(ctx context.Context, organizationID, id uuid.UUID, actor string, expiresAt *time.Time) (entities.InboxApp, string, error) {
	if s.inboxApps == nil {
		return entities.InboxApp{}, "", errInboxAppsUnavailable
	}
	old, err := s.inboxApps.keys.Get(ctx, organizationID, id)
	if err != nil {
		return entities.InboxApp{}, "", err
	}
	if old.RevokedAt != nil {
		return entities.InboxApp{}, "", apierr.Invalidf("this key was revoked; make a new inbox app instead")
	}
	app, err := s.checkDraft(ctx, organizationID, servicecontracts.InboxAppDraft{
		Name: old.Name, AllPeople: old.AllPeople, Units: old.Units, IncludeInside: old.IncludeInside,
		CanClaim: old.CanClaim, CanComplete: old.CanComplete, ExpiresAt: expiresAt,
	})
	if err != nil {
		return entities.InboxApp{}, "", err
	}
	return s.makeInboxApp(ctx, organizationID, actor, app)
}

// RevokeInboxApp stops one of the organization's apps at once.
func (s *peopleSignInService) RevokeInboxApp(ctx context.Context, organizationID, id uuid.UUID) error {
	if s.inboxApps == nil {
		return errInboxAppsUnavailable
	}
	return s.inboxApps.keys.Revoke(ctx, organizationID, id, s.now())
}

// InboxAppsOf is the People sign-in's inbox app half, or a service that says
// inbox apps are unavailable when the sign-in is not the one that keeps them.
func InboxAppsOf(signIn servicecontracts.PeopleSignInService) servicecontracts.InboxAppService {
	if svc, ok := signIn.(*peopleSignInService); ok {
		return svc
	}
	return unavailableInboxApps{}
}

type unavailableInboxApps struct{}

func (unavailableInboxApps) CreateInboxApp(context.Context, uuid.UUID, string, servicecontracts.InboxAppDraft) (entities.InboxApp, string, error) {
	return entities.InboxApp{}, "", errInboxAppsUnavailable
}

func (unavailableInboxApps) ListInboxApps(context.Context, uuid.UUID) ([]entities.InboxApp, error) {
	return nil, errInboxAppsUnavailable
}

func (unavailableInboxApps) RotateInboxApp(context.Context, uuid.UUID, uuid.UUID, string, *time.Time) (entities.InboxApp, string, error) {
	return entities.InboxApp{}, "", errInboxAppsUnavailable
}

func (unavailableInboxApps) RevokeInboxApp(context.Context, uuid.UUID, uuid.UUID) error {
	return errInboxAppsUnavailable
}

func (unavailableInboxApps) GetPersonalKeyPolicy(context.Context, uuid.UUID) (entities.PersonalKeyPolicy, error) {
	return entities.PersonalKeyPolicy{}, errInboxAppsUnavailable
}

func (unavailableInboxApps) SetPersonalKeyPolicy(context.Context, uuid.UUID, string, bool, int) (entities.PersonalKeyPolicy, error) {
	return entities.PersonalKeyPolicy{}, errInboxAppsUnavailable
}

// GetPersonalKeyPolicy is the organization's rule for its people's own keys.
func (s *peopleSignInService) GetPersonalKeyPolicy(ctx context.Context, organizationID uuid.UUID) (entities.PersonalKeyPolicy, error) {
	if s.keyPolicies == nil {
		return entities.PersonalKeyPolicy{}, errAPIKeysUnavailable
	}
	return s.keyPolicies.Get(entities.WithSystemContext(ctx), organizationID)
}

// SetPersonalKeyPolicy records the organization's rule for its people's own
// keys. Shortening the longest life caps every key already made at that long
// from now, so no key outlives what the organization allows today.
func (s *peopleSignInService) SetPersonalKeyPolicy(ctx context.Context, organizationID uuid.UUID, actor string, keysOn bool, maxDays int) (entities.PersonalKeyPolicy, error) {
	if s.keyPolicies == nil {
		return entities.PersonalKeyPolicy{}, errAPIKeysUnavailable
	}
	if !slices.Contains(entities.PersonalKeyDayChoices, maxDays) {
		return entities.PersonalKeyPolicy{}, apierr.Invalidf("a personal key may live at most 7, 14 or 30 days")
	}
	system := entities.WithSystemContext(ctx)
	policy, err := s.keyPolicies.Get(system, organizationID)
	if err != nil {
		return entities.PersonalKeyPolicy{}, err
	}
	if maxDays < policy.MaxDays {
		now := s.now().UTC()
		capped := now.Add(time.Duration(maxDays) * 24 * time.Hour)
		policy.CapFrom, policy.CappedAt = &now, &capped
	}
	policy.OrganizationID = organizationID
	policy.KeysOn = keysOn
	policy.MaxDays = maxDays
	policy.UpdatedBy = actor
	if err := s.keyPolicies.Put(system, policy); err != nil {
		return entities.PersonalKeyPolicy{}, err
	}
	return s.keyPolicies.Get(system, organizationID)
}

// distinctUnits trims unit names and drops empty and repeated ones, ignoring
// case, keeping order.
func distinctUnits(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		out = append(out, n)
	}
	return out
}
