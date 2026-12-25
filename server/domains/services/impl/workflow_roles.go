package impl

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

var errNoWorkflowRoles = apierr.Invalidf("this server does not keep roles for an organization's people")

func (s *workflowUserService) ListWorkflowRoles(ctx context.Context, organizationID uuid.UUID) ([]entities.WorkflowRole, error) {
	if s.roles == nil {
		return nil, errNoWorkflowRoles
	}
	if organizationID == uuid.Nil {
		return nil, apierr.Invalidf("an organization is required")
	}
	return s.roles.ListRoles(ctx, organizationID)
}

func (s *workflowUserService) CreateWorkflowRole(ctx context.Context, organizationID uuid.UUID, name, description string) (entities.WorkflowRole, error) {
	if s.roles == nil {
		return entities.WorkflowRole{}, errNoWorkflowRoles
	}
	if organizationID == uuid.Nil {
		return entities.WorkflowRole{}, apierr.Invalidf("an organization is required")
	}
	name, err := cleanRoleName(name)
	if err != nil {
		return entities.WorkflowRole{}, err
	}
	description, err = cleanRoleDescription(description)
	if err != nil {
		return entities.WorkflowRole{}, err
	}
	role, err := s.roles.CreateRole(ctx, organizationID, name, description)
	if err != nil {
		return role, err
	}
	logRole(ctx, organizationID, role.ID, "A role was made")
	return role, nil
}

func (s *workflowUserService) ChangeWorkflowRole(ctx context.Context, organizationID, roleID uuid.UUID, change entities.RoleChange) (entities.WorkflowRole, error) {
	if s.roles == nil {
		return entities.WorkflowRole{}, errNoWorkflowRoles
	}
	if organizationID == uuid.Nil || roleID == uuid.Nil {
		return entities.WorkflowRole{}, apierr.Invalidf("an organization and a role are required")
	}
	if change.Name == nil && change.Description == nil {
		return entities.WorkflowRole{}, apierr.Invalidf("say what to change: name or description")
	}
	if change.Name != nil {
		name, err := cleanRoleName(*change.Name)
		if err != nil {
			return entities.WorkflowRole{}, err
		}
		change.Name = &name
	}
	if change.Description != nil {
		description, err := cleanRoleDescription(*change.Description)
		if err != nil {
			return entities.WorkflowRole{}, err
		}
		change.Description = &description
	}
	role, err := s.roles.ChangeRole(ctx, organizationID, roleID, change)
	if err != nil {
		return role, err
	}
	logRole(ctx, organizationID, roleID, "A role was changed")
	return role, nil
}

func (s *workflowUserService) DeleteWorkflowRole(ctx context.Context, organizationID, roleID uuid.UUID) error {
	if s.roles == nil {
		return errNoWorkflowRoles
	}
	if organizationID == uuid.Nil || roleID == uuid.Nil {
		return apierr.Invalidf("an organization and a role are required")
	}
	if err := s.roles.DeleteRole(ctx, organizationID, roleID); err != nil {
		return err
	}
	logRole(ctx, organizationID, roleID, "A role was deleted")
	return nil
}

func (s *workflowUserService) SetPersonRoles(ctx context.Context, organizationID, personID uuid.UUID, names []string) ([]string, error) {
	if s.roles == nil {
		return nil, errNoWorkflowRoles
	}
	if organizationID == uuid.Nil || personID == uuid.Nil {
		return nil, apierr.Invalidf("an organization and a person are required")
	}
	if len(names) > entities.MaxRolesPerPerson {
		return nil, apierr.Invalidf("a person holds at most %d roles", entities.MaxRolesPerPerson)
	}
	cleaned := make([]string, 0, len(names))
	for _, name := range names {
		name, err := cleanRoleName(name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(cleaned, name) {
			cleaned = append(cleaned, name)
		}
	}
	held, err := s.roles.SetPersonRoles(ctx, organizationID, personID, cleaned)
	if err != nil {
		return nil, err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("participant_id", personID.String()).
		Int("roles", len(held)).
		Str("changed_by", callerName(ctx)).
		Msg("A person's roles were set")
	return held, nil
}

// cleanRoleName trims a role's name and refuses one that is empty, too long
// or carries control characters.
func cleanRoleName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apierr.Invalidf("a role needs a name")
	}
	if utf8.RuneCountInString(name) > entities.MaxRoleNameLength {
		return "", apierr.Invalidf("a role's name is at most %d characters", entities.MaxRoleNameLength)
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", apierr.Invalidf("a role's name cannot hold control characters")
	}
	return name, nil
}

func cleanRoleDescription(description string) (string, error) {
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > entities.MaxRoleDescriptionLength {
		return "", apierr.Invalidf("a role's description is at most %d characters", entities.MaxRoleDescriptionLength)
	}
	return description, nil
}

func logRole(ctx context.Context, organizationID, roleID uuid.UUID, msg string) {
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("role_id", roleID.String()).
		Str("changed_by", callerName(ctx)).
		Msg(msg)
}
