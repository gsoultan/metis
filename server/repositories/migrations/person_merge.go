package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personMergeVersion records which person a merged record became.
const personMergeVersion = 77

// personMergeDDL adds a nullable column and its foreign key and index. It
// rewrites no row: nobody has been merged yet. A replica still on the release
// before neither reads nor writes it, and cannot merge.
const personMergeDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "merged_into_id" uuid NULL;
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_users_merged_into_id'
               AND conrelid = 'workflow_users'::regclass) THEN
ALTER TABLE "workflow_users" ADD CONSTRAINT "fk_workflow_users_merged_into_id" FOREIGN KEY ("merged_into_id") REFERENCES "workflow_users" ("id") ON DELETE SET NULL;
END IF;
END $$;
CREATE INDEX IF NOT EXISTS "ix_workflow_users_merged_into_id" ON "workflow_users" ("merged_into_id");
`

func addPersonMerge(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personMergeDDL, nil); err != nil {
		return fmt.Errorf("add workflow_users.merged_into_id: %w", err)
	}
	return nil
}
