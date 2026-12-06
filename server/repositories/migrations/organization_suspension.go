package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// organizationSuspensionVersion adds what the platform team suspends an
// organization with: when, by whom, and why.
const organizationSuspensionVersion = 67

// organizationSuspensionDDL is the columns and index as the model declares
// them. Each column is nullable or has a default, so adding it rewrites no
// row; the index holds no row until an organization is suspended. A replica
// still on the release before reads and writes organizations as it did.
//
// Altering the table locks organizations, which every sign-in reads. The wait
// is bounded, so a long transaction holding it fails the upgrade with a clear
// error instead of queueing every sign-in behind the migration.
const organizationSuspensionDDL = `
DO $$ BEGIN
SET LOCAL lock_timeout = '2s';
ALTER TABLE "organizations" ADD COLUMN IF NOT EXISTS "suspended_at" timestamptz;
ALTER TABLE "organizations" ADD COLUMN IF NOT EXISTS "suspended_by" varchar(255) DEFAULT ''::character varying NOT NULL;
ALTER TABLE "organizations" ADD COLUMN IF NOT EXISTS "suspension_reason" varchar(1024) DEFAULT ''::character varying NOT NULL;
CREATE INDEX IF NOT EXISTS "ix_organizations_suspended" ON "organizations" ("suspended_at") WHERE (suspended_at IS NOT NULL);
END $$;
`

func addOrganizationSuspension(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, organizationSuspensionDDL, nil); err != nil {
		return fmt.Errorf("add organizations.suspended_at, suspended_by and suspension_reason: %w", err)
	}
	return nil
}
