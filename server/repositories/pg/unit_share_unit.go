package pg

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/repositories/store/unitshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
)

// syncUnitSharesOfUnit runs the sync for people who joined a unit, for a
// write that names the unit but not its organization. A unit of no
// organization is shared with nobody.
func syncUnitSharesOfUnit(ctx context.Context, ex runtime.Executor, unitID [16]byte, people ...[16]byte) error {
	unit, found, err := workflowgroup.New().Where(workflowgroup.ID.Eq(unitID)).One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the unit: %w", err)
	}
	from, ok := unit.OrganizationID.Get()
	if !found || !ok {
		return nil
	}
	return syncUnitSharesOf(ctx, ex, from, people...)
}

// endSharesOfUnit ends the shares of a unit being deleted, and the people
// shared through them.
func endSharesOfUnit(ctx context.Context, ex runtime.Executor, from, unitID [16]byte) error {
	shares, err := everyRow[unitshare.Row](ctx, ex, unitshare.New().Where(unitshare.WorkflowGroupID.Eq(unitID)))
	if err != nil {
		return fmt.Errorf("could not read the unit's shares: %w", err)
	}
	ending := make([][16]byte, 0, len(shares))
	for _, share := range shares {
		ending = append(ending, share.ID)
	}
	if err := syncEveryUnitShare(ctx, ex, from, ending...); err != nil {
		return err
	}
	if len(ending) == 0 {
		return nil
	}
	if _, err := unitshare.New().Where(unitshare.ID.In(ending...)).DeleteAll(ctx, ex); err != nil {
		return fmt.Errorf("could not end the unit's shares: %w", err)
	}
	return nil
}
