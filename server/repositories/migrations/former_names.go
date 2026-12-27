package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// formerNamesVersion adds the table of the names people and groups had
// before they were renamed.
const formerNamesVersion = 81

// formerNamesDDL makes a new, empty table. A replica on the release before
// neither reads nor writes it: it renames nobody's group, and a username it
// renames through an import leaves no former name, as before.
const formerNamesDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "former_names" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "organization_id" uuid NOT NULL,
    "kind" varchar(10) NOT NULL,
    "name" varchar(255) NOT NULL,
    "workflow_user_id" uuid,
    "workflow_group_id" uuid,
    PRIMARY KEY ("id")
);
CREATE INDEX IF NOT EXISTS "ix_former_names_workflow_user_id" ON "former_names" ("workflow_user_id");
CREATE INDEX IF NOT EXISTS "ix_former_names_workflow_group_id" ON "former_names" ("workflow_group_id");
CREATE UNIQUE INDEX IF NOT EXISTS "ux_former_names_name" ON "former_names" ("organization_id", "kind", "name");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_former_names_organization_id'
               AND conrelid = 'former_names'::regclass) THEN
ALTER TABLE "former_names" ADD CONSTRAINT "fk_former_names_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_former_names_workflow_user_id'
               AND conrelid = 'former_names'::regclass) THEN
ALTER TABLE "former_names" ADD CONSTRAINT "fk_former_names_workflow_user_id" FOREIGN KEY ("workflow_user_id") REFERENCES "workflow_users" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_former_names_workflow_group_id'
               AND conrelid = 'former_names'::regclass) THEN
ALTER TABLE "former_names" ADD CONSTRAINT "fk_former_names_workflow_group_id" FOREIGN KEY ("workflow_group_id") REFERENCES "workflow_groups" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

func addFormerNames(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, formerNamesDDL, nil); err != nil {
		return fmt.Errorf("add former_names: %w", err)
	}
	return nil
}
