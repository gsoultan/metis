package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// WorkflowRoleRepository keeps the roles an organization's people can be
// given work as, and who holds them. Every call is made for one
// organization, the caller's.
type WorkflowRoleRepository interface {
	// ListRoles returns every role of the organization, by name, with how
	// many people hold each.
	ListRoles(ctx context.Context, organizationID uuid.UUID) ([]entities.WorkflowRole, error)
	// CreateRole makes a role. A name another of its roles has is refused.
	CreateRole(ctx context.Context, organizationID uuid.UUID, name, description string) (entities.WorkflowRole, error)
	// ChangeRole renames a role or changes its description.
	ChangeRole(ctx context.Context, organizationID, roleID uuid.UUID, change entities.RoleChange) (entities.WorkflowRole, error)
	// DeleteRole removes a role, and so takes it from everybody who holds it.
	DeleteRole(ctx context.Context, organizationID, roleID uuid.UUID) error
	// SetPersonRoles makes the roles named the whole of what a person holds,
	// and returns them by name. A name that is not one of the
	// organization's roles is refused, and nothing changes.
	SetPersonRoles(ctx context.Context, organizationID, personID uuid.UUID, names []string) ([]string, error)
}
