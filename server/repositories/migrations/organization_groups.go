package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// organizationGroupsVersion lets a group be made at the organization level,
// belonging to no one project.
const organizationGroupsVersion = 76

// organizationGroupsDDL drops NOT NULL from workflow_groups.project_id. It
// rewrites no row. A replica still on the release before reads groups by
// project and so does not see the organization's groups, which is the answer
// it gave before any existed; it never writes a group without a project.
const organizationGroupsDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "workflow_groups" ALTER COLUMN "project_id" DROP NOT NULL;
`

func addOrganizationGroups(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, organizationGroupsDDL, nil); err != nil {
		return fmt.Errorf("let workflow_groups belong to no project: %w", err)
	}
	return nil
}
