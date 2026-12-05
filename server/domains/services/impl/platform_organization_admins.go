package impl

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/models"
)

// What the server's log says of the team running an organization from Global.
const (
	platformOrganizationCreated = "The platform team created an organization."
	platformAdministratorAdded  = "The platform team made an account an organization's administrator."
	platformOrganizationDeleted = "The platform team deleted an organization."
	platformAdministratorNotice = "PLATFORM_ADMINISTRATOR"
)

// administration is what the platform team service needs to give an
// organization its administrators.
type administration struct {
	users repocontracts.UserRepository
	notes repocontracts.NotificationRepository
}

// WithAdministration lets the platform team create organizations with their
// first administrator, and add administrators to any organization, telling
// the ones it already has.
func WithAdministration(users repocontracts.UserRepository, notes repocontracts.NotificationRepository) PlatformTeamOption {
	return func(s *platformTeamService) { s.administration = &administration{users: users, notes: notes} }
}

func (s *platformTeamService) CreatePlatformOrganization(ctx context.Context, name, description string,
	admin entities.OrganizationAdministrator) (entities.Organization, uuid.UUID, error) {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return entities.Organization{}, uuid.Nil, err
	}
	a, err := s.administrationOrRefuse(admin)
	if err != nil {
		return entities.Organization{}, uuid.Nil, err
	}
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" {
		return entities.Organization{}, uuid.Nil, apierr.Invalidf("an organization needs a name")
	}
	if err := s.checkAdministrator(ctx, admin); err != nil {
		return entities.Organization{}, uuid.Nil, err
	}
	now := s.now().UTC()
	org := entities.Organization{
		ID: uuid.Must(uuid.NewV7()), Name: name, Description: description, CreatedAt: now, UpdatedAt: now,
	}
	var account uuid.UUID
	// The organization and its administrator are one step: an organization
	// nobody can administer is not left behind.
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		if err := s.orgs.Create(ctx, adapters.OrganizationModelAdapter{Organization: org}.ToModel()); err != nil {
			return err
		}
		account, err = s.placeAdministrator(ctx, a, org.ID, admin)
		return err
	}); err != nil {
		return entities.Organization{}, uuid.Nil, err
	}
	s.accessChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", org.ID.String()).Str("administrator_id", account.String()).
		Msg(platformOrganizationCreated)
	return org, account, nil
}

func (s *platformTeamService) AddOrganizationAdministrator(ctx context.Context, org uuid.UUID,
	admin entities.OrganizationAdministrator) (uuid.UUID, error) {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	a, err := s.administrationOrRefuse(admin)
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.checkAdministrator(ctx, admin); err != nil {
		return uuid.Nil, err
	}
	known, err := s.orgs.Get(entities.WithSystemContext(ctx), org)
	if err != nil {
		return uuid.Nil, err
	}
	var account uuid.UUID
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		account, err = s.placeAdministrator(ctx, a, org, admin)
		return err
	}); err != nil {
		return uuid.Nil, err
	}
	s.accessChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", org.String()).Str("administrator_id", account.String()).
		Msg(platformAdministratorAdded)
	a.tellAdministrators(ctx, org, account, caller.Username, known.Name)
	return account, nil
}

func (s *platformTeamService) DeletePlatformOrganization(ctx context.Context, org uuid.UUID, confirmName string) error {
	caller, err := s.requireTeam(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(confirmName) == "" {
		return apierr.Invalidf("type the organization's name to delete it")
	}
	if err := s.uow.Do(ctx, func(ctx context.Context) error {
		return s.orgs.DeleteSuspended(ctx, org, confirmName)
	}); err != nil {
		return err
	}
	s.accessChanged()
	log.Info().Str("actor_id", caller.ID.String()).Str("actor", caller.Username).
		Str("organization", org.String()).Str("name", confirmName).Msg(platformOrganizationDeleted)
	return nil
}

// administrationOrRefuse is what gives an organization its administrators, or
// why this process cannot.
func (s *platformTeamService) administrationOrRefuse(admin entities.OrganizationAdministrator) (*administration, error) {
	if s.administration == nil || (admin.IsNew() && s.accounts == nil) {
		return nil, errNoPlatformTeam
	}
	return s.administration, nil
}

// checkAdministrator refuses an administrator who cannot be one: a new
// account without a username, or an account on the platform team, which
// belongs to no organization and works in one only by assigning itself.
func (s *platformTeamService) checkAdministrator(ctx context.Context, admin entities.OrganizationAdministrator) error {
	if admin.IsNew() {
		if strings.TrimSpace(admin.Username) == "" {
			return apierr.Invalidf("name an account that exists, or give the new administrator a username")
		}
		return nil
	}
	role, err := s.team.RoleOf(ctx, admin.AccountID)
	if err != nil {
		return err
	}
	if role != "" {
		return apierr.Invalidf("a member of the platform team belongs to no organization; " +
			"they work in one by assigning themselves")
	}
	return nil
}

// placeAdministrator makes the account an administrator of the organization:
// a new one is made in it, one that exists joins it, and one already in it
// keeps its roles there and gains the administrator's.
func (s *platformTeamService) placeAdministrator(ctx context.Context, a *administration, org uuid.UUID,
	admin entities.OrganizationAdministrator) (uuid.UUID, error) {
	// The organization is the one the writes are for, whoever the caller is.
	inOrg := entities.WithTenantContext(ctx, entities.TenantContext{TenantID: org.String()})
	if admin.IsNew() {
		account := entities.User{
			ID:       uuid.Must(uuid.NewV7()),
			Username: strings.TrimSpace(admin.Username), DisplayName: admin.DisplayName, Email: admin.Email,
			Organizations:     []*entities.Organization{{ID: org}},
			OrganizationRoles: []string{entities.RoleAdmin},
		}
		if err := s.accounts.create(inOrg, account, admin.Password); err != nil {
			return uuid.Nil, err
		}
		return account.ID, nil
	}
	existing, err := a.users.Get(entities.WithSystemContext(ctx), admin.AccountID)
	if err != nil {
		return uuid.Nil, err
	}
	if !slices.ContainsFunc(existing.Organizations, func(o models.OrganizationModel) bool {
		return uuid.UUID(o.ID) == org
	}) {
		return admin.AccountID, a.users.AddOrganizationWithRoles(inOrg, admin.AccountID, org, []string{entities.RoleAdmin})
	}
	held := existing.RolesByOrganization[models.UUID(org)]
	if slices.Contains(held, entities.RoleAdmin) {
		return admin.AccountID, nil
	}
	return admin.AccountID, a.users.SetOrganizationRoles(inOrg, admin.AccountID, org,
		append(slices.Clone(held), entities.RoleAdmin))
}

// tellAdministrators tells the organization's administrators, apart from the
// one just made, who the platform team made one of them.
func (a *administration) tellAdministrators(ctx context.Context, org, made uuid.UUID, by, orgName string) {
	sys := entities.WithSystemContext(ctx)
	members, err := a.users.ListByOrganization(sys, org)
	if err != nil {
		log.Warn().Err(err).Str("organization", org.String()).
			Msg("Could not read the organization's administrators to tell them of a new one.")
		return
	}
	name := made.String()
	for _, m := range members {
		if uuid.UUID(m.ID) == made {
			name = m.Username
		}
	}
	title := "The platform team added an administrator"
	message := fmt.Sprintf("%s of the platform team made %s an administrator of %s.", by, name, orgName)
	for _, m := range members {
		member := adapters.UserEntityAdapter{Model: m}.ToEntity()
		if member.ID == made || !member.HoldsRoleIn(org, entities.RoleAdmin) {
			continue
		}
		if err := a.notes.Create(sys, models.NotificationModel{
			UserID: member.Username, Type: platformAdministratorNotice, Title: title, Message: message,
		}); err != nil {
			log.Warn().Err(err).Str("organization", org.String()).Str("recipient", member.Username).
				Msg("Could not tell an administrator of a new one.")
		}
	}
}
