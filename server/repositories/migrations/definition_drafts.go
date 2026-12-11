package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// definitionDraftsVersion adds definition_drafts: processes being designed,
// saved on the server before anybody deploys them.
const definitionDraftsVersion = 69

// definitionDraftsDDL is the table as the model declares it in this release.
//
// The foreign key takes a lock on projects, which most requests read. The
// wait is bounded, so a long transaction holding it fails the upgrade with a
// clear error instead of queueing requests behind the migration. The table
// starts empty.
const definitionDraftsDDL = `
DO $$ BEGIN
SET LOCAL lock_timeout = '2s';
IF to_regclass('definition_drafts') IS NULL THEN
CREATE TABLE "definition_drafts" (
    "id" uuid DEFAULT gen_random_uuid() NOT NULL,
    "created_at" timestamptz DEFAULT now() NOT NULL,
    "updated_at" timestamptz DEFAULT now() NOT NULL,
    "project_id" uuid NOT NULL,
    "process_key" varchar(255) NOT NULL,
    "name" varchar(255) NOT NULL,
    "revision" int8 NOT NULL,
    "saved_by" varchar(255) NOT NULL,
    "content" jsonb NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "uq_definition_drafts_project_id_process_key" UNIQUE ("project_id", "process_key")
);
ALTER TABLE "definition_drafts" ADD CONSTRAINT "fk_definition_drafts_project_id" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE CASCADE;
END IF;
END $$;
`

func addDefinitionDrafts(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, definitionDraftsDDL, nil); err != nil {
		return fmt.Errorf("create the definition_drafts table: %w", err)
	}
	return nil
}
