package pg

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/storm/v2/runtime"
)

// projectGroups narrows a read of workflow_groups to the groups a project can
// name: the ones made in it, and the ones its organization made for every
// project. An organization-level group's name is refused while any group of
// the organization has it, so the two never answer the same name.
func projectGroups(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, q workflowgroup.Query) (workflowgroup.Query, error) {
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return q, err
	}
	return q.AnyOf(
		workflowgroup.And(workflowgroup.ProjectID.Eq(projectID)),
		workflowgroup.And(workflowgroup.ProjectID.IsNull(), workflowgroup.OrganizationID.Eq(organization)),
	), nil
}
