package impl

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

func (unavailableWorkflowUsers) ListWorkflowRoles(context.Context, uuid.UUID) ([]entities.WorkflowRole, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) CreateWorkflowRole(context.Context, uuid.UUID, string, string) (entities.WorkflowRole, error) {
	return entities.WorkflowRole{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) ChangeWorkflowRole(context.Context, uuid.UUID, uuid.UUID, entities.RoleChange) (entities.WorkflowRole, error) {
	return entities.WorkflowRole{}, apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) DeleteWorkflowRole(context.Context, uuid.UUID, uuid.UUID) error {
	return apierr.Invalidf("%s", unavailableReason)
}

func (unavailableWorkflowUsers) SetPersonRoles(context.Context, uuid.UUID, uuid.UUID, []string) ([]string, error) {
	return nil, apierr.Invalidf("%s", unavailableReason)
}
