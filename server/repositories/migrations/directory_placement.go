package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// directoryPlacementVersion marks the positions and roles a directory sync
// gave, and records which source last wrote a person and when.
const directoryPlacementVersion = 80

// directoryPlacementDDL adds two columns with a constant default and two
// nullable ones, so it rewrites no row: every position and role reads as
// given by hand, and every person as never synced, which is what they were.
// A replica still on the release before neither reads nor writes them.
const directoryPlacementDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "workflow_group_memberships" ADD COLUMN IF NOT EXISTS "from_directory" boolean DEFAULT false NOT NULL;
ALTER TABLE "workflow_user_roles" ADD COLUMN IF NOT EXISTS "from_directory" boolean DEFAULT false NOT NULL;
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "synced_from_id" uuid NULL;
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "synced_at" timestamptz NULL;
CREATE INDEX IF NOT EXISTS "ix_workflow_users_synced_from_id" ON "workflow_users" ("synced_from_id");
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_workflow_users_synced_from_id'
               AND conrelid = 'workflow_users'::regclass) THEN
ALTER TABLE "workflow_users" ADD CONSTRAINT "fk_workflow_users_synced_from_id" FOREIGN KEY ("synced_from_id") REFERENCES "participant_sources" ("id") ON DELETE SET NULL;
END IF;
END $$;
`

func addDirectoryPlacement(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, directoryPlacementDDL, nil); err != nil {
		return fmt.Errorf("add directory placement: %w", err)
	}
	return nil
}
