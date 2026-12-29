package contracts

import (
	"context"
	"time"
)

// NotificationSweeper removes the notifications nobody needs any more.
type NotificationSweeper interface {
	// ForgetUnlinkedBefore deletes the notifications about no instance that
	// were made before unreadBefore, and the read or cleared ones made before
	// readBefore, and reports how many went. One about an instance is never
	// touched: it leaves with its instance when the instance is archived.
	ForgetUnlinkedBefore(ctx context.Context, readBefore, unreadBefore time.Time) (int64, error)
}
