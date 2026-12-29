package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personShareLinkVersion records who linked a shared person to the
// receiving organization's own id and email for them, when, and through
// which import, so its People page can say so and an admin can undo it.
const personShareLinkVersion = 88

// personShareLinkDDL adds three nullable columns, so it rewrites no row:
// a share linked before says only what it was linked to. A replica on the
// release before neither reads nor writes them.
const personShareLinkDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "linked_at" timestamptz NULL;
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "linked_by" varchar(255) NULL;
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "linked_via" varchar(255) NULL;
`

func addPersonShareLink(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personShareLinkDDL, nil); err != nil {
		return fmt.Errorf("add person_shares link columns: %w", err)
	}
	return nil
}
