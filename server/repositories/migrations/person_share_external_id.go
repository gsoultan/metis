package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personShareExternalIDVersion adds the receiving organization's own id and
// email for a person shared with it, which its directory import matches on.
//
// 82, not 81: the fields-per-organization change takes 81.
const personShareExternalIDVersion = 82

// personShareExternalIDDDL adds two nullable columns and a unique index over
// the id, so it rewrites no row and every share starts with neither: the
// next import matches them by email or username and records them. A replica still
// on the release before neither reads nor writes the column.
const personShareExternalIDDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "external_id" varchar(255) NULL;
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "email" varchar(255) NULL;
CREATE UNIQUE INDEX IF NOT EXISTS "ux_person_shares_to_external_id" ON "person_shares" ("to_organization_id", "external_id");
`

func addPersonShareExternalID(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personShareExternalIDDDL, nil); err != nil {
		return fmt.Errorf("add person_shares external_id: %w", err)
	}
	return nil
}
