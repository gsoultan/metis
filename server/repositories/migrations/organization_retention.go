package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// organizationRetentionVersion adds the table of the retention periods an
// organization gives each kind of its data.
const organizationRetentionVersion = 90

// organizationRetentionDDL makes a new, empty table, so it rewrites no row
// and every organization follows the installation's settings as before.
const organizationRetentionDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "organization_retention" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "organization_id" uuid NOT NULL,
    "kind" varchar(64) NOT NULL,
    "days" integer,
    "effective_at" timestamptz NOT NULL,
    "reason" text NOT NULL,
    "set_by" varchar(255) NOT NULL,
    "set_by_id" uuid NOT NULL,
    PRIMARY KEY ("id")
);
CREATE INDEX IF NOT EXISTS "ix_organization_retention_kind" ON "organization_retention" ("organization_id", "kind", "created_at", "id");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_organization_retention_organization_id'
               AND conrelid = 'organization_retention'::regclass) THEN
ALTER TABLE "organization_retention" ADD CONSTRAINT "fk_organization_retention_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

// addOrganizationRetention adds the table to a database that does not have it.
func addOrganizationRetention(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, organizationRetentionDDL, nil); err != nil {
		return fmt.Errorf("add organization_retention: %w", err)
	}
	return nil
}
