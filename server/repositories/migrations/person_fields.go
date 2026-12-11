package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personFieldsVersion adds what a project keeps about its people, and who
// started each run: person_fields, workflow_users.fields and
// process_instances.started_by.
const personFieldsVersion = 70

// personFieldsDDL is the table, columns and index as the model declares them.
// The new columns are nullable or have a default, so adding them rewrites no
// row and a replica still on the release before reads and writes both tables
// as it did. The started_by index is over a column that is NULL on every
// existing run.
//
// Altering process_instances locks it, and every step of every run writes it.
// The wait is bounded, so a long transaction holding it fails the upgrade with
// a clear error instead of queueing the engine behind the migration.
const personFieldsDDL = `
DO $$ BEGIN
SET LOCAL lock_timeout = '2s';
IF to_regclass('person_fields') IS NULL THEN
CREATE TABLE "person_fields" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "project_id" uuid NOT NULL,
    "key" varchar(40) NOT NULL,
    "label" varchar(100) NOT NULL,
    "kind" varchar(16) NOT NULL,
    "options" jsonb DEFAULT '[]'::jsonb NOT NULL,
    "position" bigint DEFAULT 0 NOT NULL,
    PRIMARY KEY ("id")
);
ALTER TABLE "person_fields" ADD CONSTRAINT "uq_person_fields_project_id_key" UNIQUE ("project_id", "key");
ALTER TABLE "person_fields" ADD CONSTRAINT "fk_person_fields_project_id" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE;
END IF;
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "fields" jsonb DEFAULT '{}'::jsonb NOT NULL;
ALTER TABLE "process_instances" ADD COLUMN IF NOT EXISTS "started_by" varchar(255);
CREATE INDEX IF NOT EXISTS "ix_process_instances_started_by" ON "process_instances" ("project_id", "started_by");
END $$;
`

func addPersonFields(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personFieldsDDL, nil); err != nil {
		return fmt.Errorf("add person_fields, workflow_users.fields and process_instances.started_by: %w", err)
	}
	return nil
}
