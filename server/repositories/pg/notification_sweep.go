package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/notification"
)

// ForgetUnlinkedBefore deletes, a batch at a time, the notifications about no
// instance that are old enough to go: every one made before unreadBefore, and
// one made before readBefore that its recipient has read or cleared. Marked
// deleted or not: a cleared notification is one its recipient read.
//
// Only those about no instance. One about an instance is part of that
// instance's record, and leaves with it, into the archive, when the instance
// is archived; while the instance is live, running or failed or held, its
// notifications stay where its people see them. The sweep never reads or
// writes an instance.
//
// The partial index on created_at where instance_id is null makes each batch
// a range of it. readBefore must not be before unreadBefore; the sweep's
// notificationCutoffs sees to that.
func (r *notificationRepository) ForgetUnlinkedBefore(ctx context.Context, readBefore, unreadBefore time.Time, scope entities.RetentionScope) (int64, error) {
	if !entities.IsSystemContext(ctx) {
		return 0, fmt.Errorf("%w: forgetting old notifications spans every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return 0, err
	}
	// readBefore is never before unreadBefore (see notificationCutoffs), so
	// every row that goes was made before it: said outright, it is the range
	// the index is read along.
	old := notification.New().Where(notification.InstanceID.IsNull(), notification.CreatedAt.Lt(readBefore.UTC())).AnyOf(
		notification.And(notification.CreatedAt.Lt(unreadBefore.UTC())),
		notification.And(notification.CreatedAt.Lt(readBefore.UTC()), notification.IsRead.Eq(true)),
		notification.And(notification.CreatedAt.Lt(readBefore.UTC()), notification.DeletedAt.IsNotNull()),
	)
	old = notificationsIn(old, scope)
	removed, err := db.PruneInBatches(ctx, func(limit int64) (int64, error) {
		return old.Limit(limit).HardDeleteBatch(ctx, ex)
	})
	if err != nil {
		return removed, fmt.Errorf("could not forget old notifications: %w", err)
	}
	return removed, nil
}

// notificationsIn narrows q to scope's projects, or to every notification
// but theirs. A notification of no project is the installation's.
func notificationsIn(q notification.Query, scope entities.RetentionScope) notification.Query {
	switch {
	case len(scope.Only) > 0:
		return q.Where(notification.ProjectID.In(uuidsToRaw(scope.Only)...))
	case len(scope.Except) > 0:
		return q.AnyOf(notification.And(notification.ProjectID.IsNull()),
			notification.And(notification.ProjectID.NotIn(uuidsToRaw(scope.Except)...)))
	}
	return q
}
