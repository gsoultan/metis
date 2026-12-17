package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personSharesVersion adds the table of people one organization shares with
// another.
const personSharesVersion = 78

// personSharesDDL makes a new, empty table. Nothing reads it until the
// release that writes it, and a replica on the release before neither reads
// nor writes it, so nobody is shared before every replica can see a share.
const personSharesDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "person_shares" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "workflow_user_id" uuid NOT NULL,
    "from_organization_id" uuid NOT NULL,
    "to_organization_id" uuid NOT NULL,
    "shared_by" varchar(255) NOT NULL,
    "accepted_by" varchar(255),
    "accepted_at" timestamptz,
    PRIMARY KEY ("id")
);
CREATE INDEX IF NOT EXISTS "ix_person_shares_from_organization_id" ON "person_shares" ("from_organization_id");
CREATE INDEX IF NOT EXISTS "ix_person_shares_to_organization_id" ON "person_shares" ("to_organization_id");
CREATE UNIQUE INDEX IF NOT EXISTS "ux_person_shares_person_to" ON "person_shares" ("workflow_user_id", "to_organization_id");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_person_shares_from_organization_id'
               AND conrelid = 'person_shares'::regclass) THEN
ALTER TABLE "person_shares" ADD CONSTRAINT "fk_person_shares_from_organization_id" FOREIGN KEY ("from_organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_person_shares_to_organization_id'
               AND conrelid = 'person_shares'::regclass) THEN
ALTER TABLE "person_shares" ADD CONSTRAINT "fk_person_shares_to_organization_id" FOREIGN KEY ("to_organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_person_shares_workflow_user_id'
               AND conrelid = 'person_shares'::regclass) THEN
ALTER TABLE "person_shares" ADD CONSTRAINT "fk_person_shares_workflow_user_id" FOREIGN KEY ("workflow_user_id") REFERENCES "workflow_users" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

func addPersonShares(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personSharesDDL, nil); err != nil {
		return fmt.Errorf("add person_shares: %w", err)
	}
	return nil
}
