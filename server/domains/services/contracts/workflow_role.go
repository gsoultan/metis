package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// WorkflowRoleService manages the roles an organization's people can be
// given work as: Approver, Buyer, Invoice checker. A role grants nothing; a
// step's rule can match people on it.
type WorkflowRoleService interface {
	// ListWorkflowRoles returns the organization's roles, by name.
	ListWorkflowRoles(ctx context.Context, organizationID uuid.UUID) ([]entities.WorkflowRole, error)
	// CreateWorkflowRole makes a role with a name no other role has.
	CreateWorkflowRole(ctx context.Context, organizationID uuid.UUID, name, description string) (entities.WorkflowRole, error)
	// ChangeWorkflowRole renames a role or changes its description.
	ChangeWorkflowRole(ctx context.Context, organizationID, roleID uuid.UUID, change entities.RoleChange) (entities.WorkflowRole, error)
	// DeleteWorkflowRole removes a role from the organization and from
	// everybody who holds it.
	DeleteWorkflowRole(ctx context.Context, organizationID, roleID uuid.UUID) error
	// SetPersonRoles makes the roles named the whole of what a person holds.
	SetPersonRoles(ctx context.Context, organizationID, personID uuid.UUID, names []string) ([]string, error)
}
