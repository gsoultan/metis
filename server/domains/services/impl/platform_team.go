package impl

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/platformadmins"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// What the server's log says of a change to the platform team. The log is
// where a change to who holds which role is traced, and a place on the team
// is more than any role.
const (
	platformOwnerChosen         = "The installation was given its platform owner."
	platformSuperAdminAdded     = "A super administrator was added to the platform team."
	platformSuperAdminRemoved   = "A super administrator was removed from the platform team."
	platformOwnershipOffered    = "The platform owner offered the ownership to a super administrator."
	platformOwnershipWithdrawn  = "The platform owner withdrew the offer of the ownership."
	platformOwnershipHandedOver = "The platform ownership was handed over."
)

type platformTeamService struct {
	team repocontracts.PlatformTeamRepository
	orgs repocontracts.OrganizationRepository
	uow  repocontracts.UnitOfWork
	// accessChanged runs after anything changes who may reach an
	// organization, to drop what this process remembers of its members.
	accessChanged func()
	// assignments lets the team into organizations; nil where the facade
	// was built without it.
	assignments *assignments
	// accounts makes and removes the accounts the owner creates straight
	// onto the team; nil where the facade was built without it.
	accounts *teamAccounts
	// administration gives organizations their administrators from Global;
	// nil where the facade was built without it.
	administration *administration
	// overview reads the team's landing page; nil where the facade was built
	// without it.
	overview *overview
	gate     *platformadmins.Gate
	// ownerKnown is set once the installation is known to have an owner, so
	// the gate stops asking for one at every request.
	ownerKnown atomic.Bool
	now        func() time.Time
}

// PlatformTeam is the platform team's service: the team itself, and the
// organizations it runs.
type PlatformTeam interface {
	contracts.PlatformTeamService
	contracts.PlatformOrganizationService
	contracts.PlatformAssignmentService
}

// PlatformTeamOption changes what the platform team service is built with.
type PlatformTeamOption func(*platformTeamService)

// WhenAccessChanges runs fn after an organization is suspended or
// reactivated, and after a team member's assignment to one begins or ends:
// whatever changes who may work where.
func WhenAccessChanges(fn func()) PlatformTeamOption {
	return func(s *platformTeamService) { s.accessChanged = fn }
}

// teamAccounts is what the team service creates its Global accounts with.
type teamAccounts struct {
	create func(ctx context.Context, account entities.User, password string) error
	remove func(ctx context.Context, id uuid.UUID) error
}

// WithAccounts lets the owner create an account straight onto the team, with
// what creates and removes accounts everywhere else.
func WithAccounts(create func(ctx context.Context, account entities.User, password string) error,
	remove func(ctx context.Context, id uuid.UUID) error) PlatformTeamOption {
	return func(s *platformTeamService) { s.accounts = &teamAccounts{create: create, remove: remove} }
}

// NewPlatformTeamService returns the platform team over its repositories. It
// reads METIS_PLATFORM_ADMINS once, here.
func NewPlatformTeamService(team repocontracts.PlatformTeamRepository, orgs repocontracts.OrganizationRepository,
	uow repocontracts.UnitOfWork, options ...PlatformTeamOption) PlatformTeam {
	if team == nil || orgs == nil || uow == nil {
		panic("impl: a platform team service needs its repositories and a unit of work")
	}
	s := &platformTeamService{team: team, orgs: orgs, uow: uow, now: time.Now, accessChanged: func() {}}
	for _, option := range options {
		option(s)
	}
	s.gate = platformadmins.New(s)
	return s
}

func (s *platformTeamService) PlatformRole(ctx context.Context, account uuid.UUID) (string, error) {
	if err := s.ensureOwner(ctx); err != nil {
		return "", err
	}
	return s.team.RoleOf(ctx, account)
}

// ensureOwner gives an installation that has no owner one: the first account
// the operator names, or, when they name none, the longest-serving super
// administrator, then the account that set the installation up. Until one of
// them exists it asks again at the next request.
func (s *platformTeamService) ensureOwner(ctx context.Context) error {
	if s.ownerKnown.Load() {
		return nil
	}
	owner, err := s.team.EnsureOwner(ctx, s.gate.Order())
	if err != nil {
		return err
	}
	if owner != uuid.Nil && s.ownerKnown.CompareAndSwap(false, true) {
		log.Info().Str("owner_id", owner.String()).Msg(platformOwnerChosen)
	}
	return nil
}

func (s *platformTeamService) PlatformStanding(ctx context.Context) (entities.PlatformStanding, error) {
	caller := signedIn(ctx)
	if caller == nil || caller.ID == uuid.Nil {
		return entities.PlatformStanding{}, nil
	}
	return s.standingOf(ctx, caller.ID)
}

func (s *platformTeamService) standingOf(ctx context.Context, account uuid.UUID) (entities.PlatformStanding, error) {
	if err := s.ensureOwner(ctx); err != nil {
		return entities.PlatformStanding{}, err
	}
	member, found, err := s.team.Member(ctx, account)
	if err != nil {
		return entities.PlatformStanding{}, err
	}
	standing := entities.PlatformStanding{NamedByOperator: s.gate.Named(account)}
	if found {
		standing.Role = member.Role
		standing.OwnershipOffered = member.OwnershipOfferedAt != nil
	}
	return standing, nil
}

func (s *platformTeamService) ListPlatformTeam(ctx context.Context) ([]entities.PlatformTeamMember, error) {
	if _, err := s.requireTeam(ctx); err != nil {
		return nil, err
	}
	return s.team.List(ctx)
}

func (s *platformTeamService) AddSuperAdmin(ctx context.Context, account uuid.UUID) error {
	caller, err := s.requireOwner(ctx)
	if err != nil {
		return err
	}
	if account == uuid.Nil {
		return apierr.Invalidf("say which account to add")
	}
	if err := s.team.AddSuperAdmin(ctx, account, caller.Username); err != nil {
		return err
	}
	tracePlatformTeam(caller, platformSuperAdminAdded, account)
	return nil
}

func (s *platformTeamService) CreateSuperAdmin(ctx context.Context, account entities.User, password string) (uuid.UUID, error) {
	caller, err := s.requireOwner(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if s.accounts == nil {
		return uuid.Nil, errNoPlatformTeam
	}
	if strings.TrimSpace(account.Username) == "" {
		return uuid.Nil, apierr.Invalidf("a new super administrator needs a username")
	}
	// Global is no organization: the account belongs to none, and holds no
	// role, until it is assigned to one.
	account.ID = uuid.Must(uuid.NewV7())
	account.Organizations, account.Roles, account.RolesByOrganization, account.OrganizationRoles = nil, nil, nil, nil
	if err := s.accounts.create(ctx, account, password); err != nil {
		return uuid.Nil, err
	}
	if err := s.team.AddSuperAdmin(ctx, account.ID, caller.Username); err != nil {
		// The account is no use off the team, and nobody else could reach it.
		if derr := s.accounts.remove(entities.WithSystemContext(ctx), account.ID); derr != nil {
			return uuid.Nil, errors.Join(err, fmt.Errorf("and could not remove the account again: %w", derr))
		}
		return uuid.Nil, err
	}
	tracePlatformTeam(caller, platformSuperAdminAdded, account.ID)
	return account.ID, nil
}

func (s *platformTeamService) RemoveSuperAdmin(ctx context.Context, account uuid.UUID) error {
	caller, err := s.requireOwner(ctx)
	if err != nil {
		return err
	}
	// Leaving the team ends what being on it let the account into.
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		if err := s.team.RemoveSuperAdmin(ctx, account); err != nil {
			return err
		}
		if s.assignments == nil {
			return nil
		}
		return s.assignments.repo.EndAll(ctx, account, s.now())
	}); err != nil {
		return err
	}
	s.accessChanged()
	tracePlatformTeam(caller, platformSuperAdminRemoved, account)
	return nil
}

func (s *platformTeamService) OfferPlatformOwnership(ctx context.Context, to uuid.UUID) error {
	caller, err := s.requireOwner(ctx)
	if err != nil {
		return err
	}
	// One offer at a time: the one standing is withdrawn in the same step.
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		return s.team.OfferOwnership(ctx, to, s.now())
	}); err != nil {
		return err
	}
	tracePlatformTeam(caller, platformOwnershipOffered, to)
	return nil
}

func (s *platformTeamService) WithdrawPlatformOwnershipOffer(ctx context.Context) error {
	caller, err := s.requireOwner(ctx)
	if err != nil {
		return err
	}
	if err := s.team.WithdrawOwnershipOffers(ctx); err != nil {
		return err
	}
	tracePlatformTeam(caller, platformOwnershipWithdrawn, uuid.Nil)
	return nil
}

func (s *platformTeamService) AcceptPlatformOwnership(ctx context.Context) error {
	caller := signedIn(ctx)
	if caller == nil || caller.ID == uuid.Nil {
		return apierr.Forbiddenf("sign in with the account the ownership was offered to")
	}
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		return s.team.TakeOwnership(ctx, caller.ID)
	}); err != nil {
		return err
	}
	tracePlatformTeam(*caller, platformOwnershipHandedOver, caller.ID)
	return nil
}

// requireTeam is the signed-in account, which has to be on the team.
func (s *platformTeamService) requireTeam(ctx context.Context) (entities.User, error) {
	caller := signedIn(ctx)
	if caller == nil || caller.ID == uuid.Nil {
		return entities.User{}, apierr.Forbiddenf("this is for the platform team only")
	}
	standing, err := s.standingOf(ctx, caller.ID)
	if err != nil {
		return entities.User{}, err
	}
	if !standing.OnTeam() {
		return entities.User{}, apierr.Forbiddenf("this is for the platform team only")
	}
	return *caller, nil
}

// requireOwner is the signed-in account, which has to have the owner's
// authority: be the owner, or be named by the operator.
func (s *platformTeamService) requireOwner(ctx context.Context) (entities.User, error) {
	caller := signedIn(ctx)
	if caller == nil || caller.ID == uuid.Nil {
		return entities.User{}, notThePlatformOwner()
	}
	standing, err := s.standingOf(ctx, caller.ID)
	if err != nil {
		return entities.User{}, err
	}
	if !standing.ActsAsOwner() {
		return entities.User{}, notThePlatformOwner()
	}
	return *caller, nil
}

func notThePlatformOwner() error {
	return apierr.Forbiddenf("only the platform owner decides who runs the platform; whoever operates the "+
		"installation can act as the owner by adding their account id to %s", platformadmins.Env)
}

// tracePlatformTeam says in the server's log who changed the team, and whose
// place on it. It is written after the change has been made, and cannot fail
// it.
func tracePlatformTeam(actor entities.User, what string, target uuid.UUID) {
	line := log.Info().Str("actor_id", actor.ID.String()).Str("actor", actor.Username)
	if target != uuid.Nil {
		line = line.Str("target_id", target.String())
	}
	line.Msg(what)
}
