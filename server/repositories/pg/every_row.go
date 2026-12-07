package pg

import (
	"context"
	"math"

	"github.com/gsoultan/storm/v2/runtime"
)

// everyRowBatch is how many rows a read that has to see everything takes at a
// time. The same as the store's own default, so a read that used to stop at a
// thousand now takes the thousand it always took and then asks for the next.
const everyRowBatch = 1000

// allRows lifts the store's default limit for a read that has to see every row
// in one statement: one whose order has ties that carry meaning, which a keyset
// cursor cannot page through without breaking them (see auditRepository.list).
// Prefer everyRow wherever the order can be made unique.
const allRows = math.MaxInt64

// keysetQuery is the part of a generated query a keyset walk needs.
type keysetQuery[R any, Q any] interface {
	Limit(n int64) Q
	After(r R) Q
	All(ctx context.Context, ex runtime.Executor, dst []R) ([]R, error)
}

// everyRow returns every row q matches, a batch at a time.
//
// A generated query starts with a limit of a thousand rows (storm's New). That
// is a guard on one read, not a statement about the table: a read that relies on
// it gets the first thousand rows and no sign that there were more. Right for a
// screen, and wrong for anything that acts on every row it is given — a signal
// owed to every waiting instance, a migration of every running one — which is
// what this is for.
//
// It pages on the query's order with a keyset cursor, so the order has to be
// unique for the cursor to be a position rather than a tie. The default, the
// primary key, is; an explicit order must end in one.
func everyRow[R any, Q keysetQuery[R, Q]](ctx context.Context, ex runtime.Executor, q Q) ([]R, error) {
	var rows []R
	err := everyBatch(ctx, ex, q, everyRowBatch, func(batch []R) error {
		rows = append(rows, batch...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// everyBatch hands every row q matches to visit, size rows at a time, in q's
// order.
//
// everyRow for a read too large to hold at once: a definition carries its whole
// graph, so a walk over every version a project has deployed holds one batch
// rather than all of them. The order has to be unique, as for everyRow.
func everyBatch[R any, Q keysetQuery[R, Q]](ctx context.Context, ex runtime.Executor, q Q, size int64, visit func([]R) error) error {
	next := q.Limit(size)
	for {
		batch, err := next.All(ctx, ex, nil)
		if err != nil {
			return err
		}
		if len(batch) > 0 {
			if err := visit(batch); err != nil {
				return err
			}
		}
		if int64(len(batch)) < size {
			return nil
		}
		next = q.Limit(size).After(batch[len(batch)-1])
	}
}

// everyGroup returns every group a declared aggregation yields, a page at a
// time. page reads the groups from offset on, at most everyRowBatch of them;
// an aggregation is ordered by its grouping columns, so an offset is a
// position.
func everyGroup[R any](page func(offset int64) ([]R, error)) ([]R, error) {
	var groups []R
	for {
		batch, err := page(int64(len(groups)))
		if err != nil {
			return nil, err
		}
		groups = append(groups, batch...)
		if int64(len(batch)) < everyRowBatch {
			return groups, nil
		}
	}
}
