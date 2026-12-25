package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// positionsAndRolesVersion turns a unit membership into a position, with a
// title, a manager and dates, and adds the roles people can be given work as.
const positionsAndRolesVersion = 79

// positionsAndRolesDDL adds nullable columns to workflow_group_memberships,
// so it rewrites no row and every membership reads as a position with no
// title, no manager and no end, which is what it was. The two role tables are
// new and empty. A replica still on the release before neither reads nor
// writes any of it.
const positionsAndRolesDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "title" varchar(120) NULL;
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "reports_to_id" uuid NULL;
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "valid_from" timestamptz NULL;
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "valid_until" timestamptz NULL;
CREATE INDEX IF NOT EXISTS "ix_workflow_group_memberships_reports_to_id" ON "workflow_group_memberships" ("reports_to_id");
CREATE TABLE IF NOT EXISTS "workflow_roles" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "organization_id" uuid NOT NULL,
    "name" varchar(80) NOT NULL,
    "description" varchar(500),
    PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX IF NOT EXISTS "ux_workflow_roles_organization_name" ON "workflow_roles" ("organization_id", "name");
CREATE TABLE IF NOT EXISTS "workflow_user_roles" (
    "workflow_user_id" uuid NOT NULL,
    "workflow_role_id" uuid NOT NULL,
    PRIMARY KEY ("workflow_user_id", "workflow_role_id")
);
CREATE INDEX IF NOT EXISTS "ix_workflow_user_roles_workflow_role_id" ON "workflow_user_roles" ("workflow_role_id");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_group_memberships_reports_to_id'
               AND conrelid = 'workflow_group_memberships'::regclass) THEN
ALTER TABLE "workflow_group_memberships" ADD CONSTRAINT "fk_workflow_group_memberships_reports_to_id" FOREIGN KEY ("reports_to_id") REFERENCES "workflow_users" ("id") ON DELETE SET NULL;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_roles_organization_id'
               AND conrelid = 'workflow_roles'::regclass) THEN
ALTER TABLE "workflow_roles" ADD CONSTRAINT "fk_workflow_roles_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_user_roles_workflow_role_id'
               AND conrelid = 'workflow_user_roles'::regclass) THEN
ALTER TABLE "workflow_user_roles" ADD CONSTRAINT "fk_workflow_user_roles_workflow_role_id" FOREIGN KEY ("workflow_role_id") REFERENCES "workflow_roles" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_user_roles_workflow_user_id'
               AND conrelid = 'workflow_user_roles'::regclass) THEN
ALTER TABLE "workflow_user_roles" ADD CONSTRAINT "fk_workflow_user_roles_workflow_user_id" FOREIGN KEY ("workflow_user_id") REFERENCES "workflow_users" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

func addPositionsAndRoles(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, positionsAndRolesDDL, nil); err != nil {
		return fmt.Errorf("add positions and roles: %w", err)
	}
	return nil
}
