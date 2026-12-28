package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personalKeyPoliciesVersion makes people's own API keys short-lived: it adds
// personal_key_policies, where an organization turns them off or sets how
// long one lives, and an end date on every key.
const personalKeyPoliciesVersion = 86

// personalKeyPoliciesDDL adds a new table and a nullable column, and gives
// every live key that has no end date one thirty days from now, so a system
// using one keeps working while its owner makes a new one. A replica on the
// release before neither reads the table nor the column, and goes on
// accepting those keys until it is upgraded.
const personalKeyPoliciesDDL = `
SET LOCAL lock_timeout = '2s';
CREATE TABLE IF NOT EXISTS "personal_key_policies" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "organization_id" uuid NOT NULL,
    "keys_off" boolean NOT NULL,
    "max_days" bigint NOT NULL,
    "updated_by" varchar(255) NOT NULL,
    "cap_from" timestamptz,
    "capped_at" timestamptz,
    PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX IF NOT EXISTS "ux_personal_key_policies_organization_id" ON "personal_key_policies" ("organization_id");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_personal_key_policies_organization_id'
               AND conrelid = 'personal_key_policies'::regclass) THEN
ALTER TABLE "personal_key_policies" ADD CONSTRAINT "fk_personal_key_policies_organization_id" FOREIGN KEY ("organization_id") REFERENCES "organizations" ("id");
END IF;
END $$;
ALTER TABLE "person_api_keys" ADD COLUMN IF NOT EXISTS "expires_at" timestamptz;
UPDATE "person_api_keys" SET "expires_at" = now() + interval '30 days'
 WHERE "expires_at" IS NULL AND "revoked_at" IS NULL;
`

func addPersonalKeyPolicies(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personalKeyPoliciesDDL, nil); err != nil {
		return fmt.Errorf("add personal_key_policies: %w", err)
	}
	return nil
}
