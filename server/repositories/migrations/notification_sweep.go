package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// notificationSweepVersion adds the index the notification retention sweep
// reads: the notifications about no instance, by when they were made.
const notificationSweepVersion = 89

// notificationSweepDDL builds a partial index. It holds writes to
// notifications while it builds, which is as long as it takes to read the
// rows that name no instance: those about an instance are not in it.
const notificationSweepDDL = `
SET LOCAL lock_timeout = '2s';
CREATE INDEX IF NOT EXISTS "ix_notifications_unlinked_created" ON "notifications" ("created_at") WHERE (instance_id IS NULL);
`

// addNotificationSweep adds the index to a database that does not have it.
func addNotificationSweep(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, notificationSweepDDL, nil); err != nil {
		return fmt.Errorf("add the notification sweep index: %w", err)
	}
	return nil
}
