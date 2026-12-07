package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// platformAssignmentsVersion adds platform_assignments: a platform team
// member let into one organization, with one role, for a while.
const platformAssignmentsVersion = 68

// platformAssignmentsDDL is the table as the model declares it in this
// release.
//
// The foreign keys take locks on users and organizations, which every
// sign-in reads. The wait is bounded, so a long transaction holding either
// fails the upgrade with a clear error instead of queueing every sign-in
// behind the migration. The table starts empty.
const platformAssignmentsDDL = `
DO $$ BEGIN
SET LOCAL lock_timeout = '2s';
IF to_regclass('platform_assignments') IS NULL THEN
CREATE TABLE "platform_assignments" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "user_id" uuid NOT NULL,
    "organization_id" uuid NOT NULL,
    "role" varchar(64) NOT NULL,
    "reason" varchar(1024) NOT NULL,
    "expires_at" timestamptz NOT NULL,
    "ended_at" timestamptz,
    PRIMARY KEY ("id")
);
CREATE INDEX "ix_platform_assignments_open" ON "platform_assignments" ("user_id", "expires_at") WHERE (ended_at IS NULL);
CREATE INDEX "ix_platform_assignments_organization" ON "platform_assignments" ("organization_id", "created_at" DESC);
ALTER TABLE "platform_assignments" ADD CONSTRAINT "fk_platform_assignments_user_id" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
ALTER TABLE "platform_assignments" ADD CONSTRAINT "fk_platform_assignments_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

func addPlatformAssignments(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, platformAssignmentsDDL, nil); err != nil {
		return fmt.Errorf("create the platform_assignments table: %w", err)
	}
	return nil
}
