package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

// ReportersOf reads who reports to each of managers through a position held
// now: a position outside its dates names nobody's manager.
func (r *workflowUserRepository) ReportersOf(ctx context.Context, managers []uuid.UUID) (map[uuid.UUID][]string, error) {
	out := map[uuid.UUID][]string{}
	if len(managers) == 0 {
		return out, nil
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	positions, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.ReportsToID.In(uuidsToRaw(managers)...)))
	if err != nil {
		return nil, fmt.Errorf("could not read who reports to whom: %w", err)
	}
	now := time.Now()
	reporterOf := map[uuid.UUID][]uuid.UUID{}
	var reporters []uuid.UUID
	for _, p := range positions {
		manager, ok := p.ReportsToID.Get()
		if !ok || !entities.HeldAt(now, nullTime(p.ValidFrom.Get()), nullTime(p.ValidUntil.Get())) {
			continue
		}
		reporterOf[manager] = append(reporterOf[manager], p.WorkflowUserID)
		reporters = append(reporters, p.WorkflowUserID)
	}
	if len(reporters) == 0 {
		return out, nil
	}
	rows, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().Where(workflowuser.ID.In(uuidsToRaw(reporters)...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the people who report: %w", err)
	}
	names := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		names[row.ID] = row.Username
	}
	for manager, ids := range reporterOf {
		for _, id := range ids {
			// A reporter who was deleted needs nobody.
			if name, ok := names[id]; ok {
				out[manager] = append(out[manager], name)
			}
		}
	}
	return out, nil
}

func nullTime(t time.Time, ok bool) *time.Time {
	if !ok {
		return nil
	}
	return &t
}
