package impl

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/models"
)

// What the server's log says of an assignment.
const (
	platformAssigned         = "A platform team member assigned themselves to an organization."
	platformAssignmentEnded  = "A platform team member ended their assignment to an organization."
	platformAssignmentNotice = "PLATFORM_ACCESS"
)

// maxAssignmentsListed bounds an organization's list of who was let in.
const maxAssignmentsListed = 500

// assignments is what the platform team service needs to let its members into
// organizations.
type assignments struct {
	repo  repocontracts.PlatformAssignmentRepository
	users repocontracts.UserRepository
	notes repocontracts.NotificationRepository
}

// WithAssignments lets the platform team assign itself to organizations,
// telling each organization's administrators.
func WithAssignments(repo repocontracts.PlatformAssignmentRepository, users repocontracts.UserRepository,
	notes repocontracts.NotificationRepository) PlatformTeamOption {
	return func(s *platformTeamService) { s.assignments = &assignments{repo: repo, users: users, notes: notes} }
}

func (s *platformTeamService) AssignToOrganization(ctx context.Context, org uuid.UUID, role, reason string, days int) (entities.PlatformAssignment, error) {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return entities.PlatformAssignment{}, err
	}
	a, err := s.assignmentsOrRefuse()
	if err != nil {
		return entities.PlatformAssignment{}, err
	}
	name, known := builtInRole(role)
	if !known {
		return entities.PlatformAssignment{}, apierr.Invalidf("%q is not a role here; choose one of %s",
			role, strings.Join(builtInRoleNames(), ", "))
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return entities.PlatformAssignment{}, apierr.Invalidf("a reason is required: the organization's administrators are told it")
	}
	if utf8.RuneCountInString(reason) > maxSuspensionReason || len(reason) > maxSuspensionReason {
		return entities.PlatformAssignment{}, apierr.Invalidf("a reason is at most %d characters", maxSuspensionReason)
	}
	switch {
	case days == 0:
		days = entities.PlatformAssignmentDefaultDays
	case days < 1 || days > entities.PlatformAssignmentMaxDays:
		return entities.PlatformAssignment{}, apierr.Invalidf("an assignment lasts from 1 to %d days",
			entities.PlatformAssignmentMaxDays)
	}
	suspended, err := s.orgs.SuspendedIDs(ctx)
	if err != nil {
		return entities.PlatformAssignment{}, err
	}
	for _, id := range suspended {
		if id == org {
			return entities.PlatformAssignment{}, apierr.Invalidf("that organization is suspended; reactivate it first")
		}
	}

	now := s.now().UTC()
	var made entities.PlatformAssignment
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		made, err = a.repo.Assign(ctx, entities.PlatformAssignment{
			AccountID: caller.ID, OrganizationID: org, Role: name, Reason: reason,
			AssignedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour),
		})
		return err
	}); err != nil {
		return entities.PlatformAssignment{}, err
	}
	made.Username = caller.Username
	s.accessChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", org.String()).Str("role", name).Str("reason", reason).
		Time("expires_at", made.ExpiresAt).Msg(platformAssigned)
	a.tellAdministrators(ctx, made)
	return made, nil
}

func (s *platformTeamService) EndAssignment(ctx context.Context, org uuid.UUID) error {
	caller := signedIn(ctx)
	if caller == nil || caller.ID == uuid.Nil {
		return apierr.Forbiddenf("this is for the platform team only")
	}
	a, err := s.assignmentsOrRefuse()
	if err != nil {
		return err
	}
	if err := a.repo.End(ctx, caller.ID, org, s.now()); err != nil {
		return err
	}
	s.accessChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", org.String()).Msg(platformAssignmentEnded)
	return nil
}

func (s *platformTeamService) ListMyAssignments(ctx context.Context) ([]entities.PlatformAssignment, error) {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.assignmentsOrRefuse()
	if err != nil {
		return nil, err
	}
	open, err := a.repo.Open(ctx, caller.ID, s.now())
	if err != nil {
		return nil, err
	}
	// The names are read as the system: the caller is in Global, and the
	// strict tenant scope shows a request for no organization none.
	sys := entities.WithSystemContext(ctx)
	for i := range open {
		if org, err := s.orgs.Get(sys, open[i].OrganizationID); err == nil {
			open[i].OrganizationName = org.Name
		}
		open[i].Username = caller.Username
	}
	return open, nil
}

func (s *platformTeamService) ListOrganizationAssignments(ctx context.Context, org uuid.UUID) ([]entities.PlatformAssignment, error) {
	if _, err := s.requireTeam(ctx); err != nil {
		return nil, err
	}
	a, err := s.assignmentsOrRefuse()
	if err != nil {
		return nil, err
	}
	return a.repo.ForOrganization(ctx, org, maxAssignmentsListed)
}

func (s *platformTeamService) ListPlatformAccess(ctx context.Context) ([]entities.PlatformAssignment, error) {
	caller := signedIn(ctx)
	org := entities.ActingOrganization(ctx)
	if caller == nil || org == uuid.Nil || !caller.HoldsRoleIn(org, entities.RoleAdmin) {
		return nil, apierr.Forbiddenf("the organization's administrators read who of the platform team was let in")
	}
	a, err := s.assignmentsOrRefuse()
	if err != nil {
		return nil, err
	}
	return a.repo.ForOrganization(ctx, org, maxAssignmentsListed)
}

func (s *platformTeamService) assignmentsOrRefuse() (*assignments, error) {
	if s.assignments == nil {
		return nil, errNoPlatformTeam
	}
	return s.assignments, nil
}

// tellAdministrators leaves each administrator of the organization a
// notification. Best effort: the assignment stands, and the log has it,
// whether or not every note was written.
func (a *assignments) tellAdministrators(ctx context.Context, made entities.PlatformAssignment) {
	sys := entities.WithSystemContext(ctx)
	members, err := a.users.ListByOrganization(sys, made.OrganizationID)
	if err != nil {
		log.Warn().Err(err).Str("organization", made.OrganizationID.String()).
			Msg("Could not read the organization's administrators to tell them of a platform assignment.")
		return
	}
	title := fmt.Sprintf("%s of the platform team is in your organization", made.Username)
	message := fmt.Sprintf("%s assigned themselves to %s as %s until %s: %s",
		made.Username, made.OrganizationName, made.Role, made.ExpiresAt.Format(time.RFC1123), made.Reason)
	for _, m := range members {
		member := adapters.UserEntityAdapter{Model: m}.ToEntity()
		if member.ID == made.AccountID || !member.HoldsRoleIn(made.OrganizationID, entities.RoleAdmin) {
			continue
		}
		if err := a.notes.Create(sys, models.NotificationModel{
			UserID: member.Username, Type: platformAssignmentNotice, Title: title, Message: message,
		}); err != nil {
			log.Warn().Err(err).Str("organization", made.OrganizationID.String()).Str("recipient", member.Username).
				Msg("Could not tell an administrator of a platform assignment.")
		}
	}
}
