package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// unitSharesVersion adds the table of units one organization shares with
// another, and the column that says which unit share a person is shared
// through.
const unitSharesVersion = 87

// unitSharesDDL makes a new, empty table and adds a nullable column, so it
// rewrites no row: every existing share is a share of the person alone. A
// replica on the release before neither reads nor writes either.
const unitSharesDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "unit_shares" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "workflow_group_id" uuid NOT NULL,
    "from_organization_id" uuid NOT NULL,
    "to_organization_id" uuid NOT NULL,
    "shared_by" varchar(255) NOT NULL,
    "accepted_by" varchar(255),
    "accepted_at" timestamptz,
    PRIMARY KEY ("id")
);
CREATE INDEX IF NOT EXISTS "ix_unit_shares_from_organization_id" ON "unit_shares" ("from_organization_id");
CREATE INDEX IF NOT EXISTS "ix_unit_shares_to_organization_id" ON "unit_shares" ("to_organization_id");
CREATE UNIQUE INDEX IF NOT EXISTS "ux_unit_shares_unit_to" ON "unit_shares" ("workflow_group_id", "to_organization_id");
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "unit_share_id" uuid NULL;
CREATE INDEX IF NOT EXISTS "ix_person_shares_unit_share_id" ON "person_shares" ("unit_share_id");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_unit_shares_workflow_group_id'
               AND conrelid = 'unit_shares'::regclass) THEN
ALTER TABLE "unit_shares" ADD CONSTRAINT "fk_unit_shares_workflow_group_id" FOREIGN KEY ("workflow_group_id") REFERENCES "workflow_groups" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_unit_shares_from_organization_id'
               AND conrelid = 'unit_shares'::regclass) THEN
ALTER TABLE "unit_shares" ADD CONSTRAINT "fk_unit_shares_from_organization_id" FOREIGN KEY ("from_organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_unit_shares_to_organization_id'
               AND conrelid = 'unit_shares'::regclass) THEN
ALTER TABLE "unit_shares" ADD CONSTRAINT "fk_unit_shares_to_organization_id" FOREIGN KEY ("to_organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_person_shares_unit_share_id'
               AND conrelid = 'person_shares'::regclass) THEN
ALTER TABLE "person_shares" ADD CONSTRAINT "fk_person_shares_unit_share_id" FOREIGN KEY ("unit_share_id") REFERENCES "unit_shares" ("id") ON DELETE SET NULL;
END IF;
END $$;
`

func addUnitShares(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, unitSharesDDL, nil); err != nil {
		return fmt.Errorf("add unit_shares: %w", err)
	}
	return nil
}
