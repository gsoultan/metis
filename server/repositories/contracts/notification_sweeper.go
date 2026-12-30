package contracts

import (
	"context"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// NotificationSweeper removes the notifications nobody needs any more.
type NotificationSweeper interface {
	// ForgetUnlinkedBefore deletes the notifications about no instance that
	// were made before unreadBefore, and the read or cleared ones made before
	// readBefore, and reports how many went. One about an instance is never
	// touched: it leaves with its instance when the instance is archived.
	// scope names projects: a notification of no project is the
	// installation's.
	ForgetUnlinkedBefore(ctx context.Context, readBefore, unreadBefore time.Time, scope entities.RetentionScope) (int64, error)
}
