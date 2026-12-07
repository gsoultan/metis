package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// platformTeamVersion adds platform_team, the owner and super administrators
// who run the installation above every organization.
const platformTeamVersion = 66

// platformTeamDDL is the table as the model declares it in this release.
//
// The foreign key takes a lock on users, which every request's sign-in reads.
// It is bounded, so a long transaction holding users fails the upgrade with a
// clear error instead of queueing every sign-in behind the migration.
//
// The table starts empty. The owner is chosen when the server first needs
// one, from the accounts that exist then: see PlatformTeamRepository.EnsureOwner.
const platformTeamDDL = `
DO $$ BEGIN
SET LOCAL lock_timeout = '2s';
IF to_regclass('platform_team') IS NULL THEN
CREATE TABLE "platform_team" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "user_id" uuid NOT NULL,
    "role" varchar(16) NOT NULL,
    "granted_by" varchar(255) NOT NULL,
    "ownership_offered_at" timestamptz,
    PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX "ux_platform_team_user" ON "platform_team" ("user_id");
CREATE UNIQUE INDEX "ux_platform_team_owner" ON "platform_team" ("role") WHERE ((role)::text = 'OWNER'::text);
ALTER TABLE "platform_team" ADD CONSTRAINT "fk_platform_team_user_id" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

func addPlatformTeam(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, platformTeamDDL, nil); err != nil {
		return fmt.Errorf("create the platform_team table: %w", err)
	}
	return nil
}
