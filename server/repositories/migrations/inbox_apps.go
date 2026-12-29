package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// inboxAppsVersion adds inbox_apps, the keys an organization gives
// third-party apps to act on people's inboxes for them.
const inboxAppsVersion = 85

// inboxAppsDDL makes a new, empty table. A replica on the release before
// neither reads nor writes it, and accepts no inbox app key.
const inboxAppsDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "inbox_apps" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "organization_id" uuid NOT NULL,
    "name" varchar(100) NOT NULL,
    "prefix" varchar(16) NOT NULL,
    "token_hash" varchar(64) NOT NULL,
    "all_people" boolean NOT NULL,
    "units" jsonb NOT NULL,
    "include_inside" boolean NOT NULL,
    "can_claim" boolean NOT NULL,
    "can_complete" boolean NOT NULL,
    "created_by" varchar(255) NOT NULL,
    "expires_at" timestamptz,
    "last_used_at" timestamptz,
    "revoked_at" timestamptz,
    PRIMARY KEY ("id")
);
CREATE INDEX IF NOT EXISTS "ix_inbox_apps_organization_id" ON "inbox_apps" ("organization_id");
CREATE UNIQUE INDEX IF NOT EXISTS "ux_inbox_apps_token_hash" ON "inbox_apps" ("token_hash");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_inbox_apps_organization_id'
               AND conrelid = 'inbox_apps'::regclass) THEN
ALTER TABLE "inbox_apps" ADD CONSTRAINT "fk_inbox_apps_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id");
END IF;
END $$;
`

func addInboxApps(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, inboxAppsDDL, nil); err != nil {
		return fmt.Errorf("add inbox_apps: %w", err)
	}
	return nil
}
