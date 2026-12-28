package pg

import (
	"context"
	"fmt"
	"slices"

	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/unitshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
)

// unitsOfShares names the unit each unit share among the rows' is of, by
// unit share.
func unitsOfShares(ctx context.Context, ex runtime.Executor, rows []personshare.Row) (map[[16]byte]entities.UnitRef, error) {
	out := map[[16]byte]entities.UnitRef{}
	var ids [][16]byte
	for _, row := range rows {
		if id, ok := row.UnitShareID.Get(); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	slices.SortFunc(ids, compareKeys)
	shares, err := everyRow[unitshare.Row](ctx, ex, unitshare.New().Where(unitshare.ID.In(slices.Compact(ids)...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the unit shares: %w", err)
	}
	names, err := unitNames(ctx, ex, shares)
	if err != nil {
		return nil, err
	}
	for _, share := range shares {
		out[share.ID] = entities.UnitRef{ID: share.WorkflowGroupID, Name: names[share.WorkflowGroupID]}
	}
	return out, nil
}

// unitNames reads the names of the units the unit shares are of, by unit.
func unitNames(ctx context.Context, ex runtime.Executor, shares []unitshare.Row) (map[[16]byte]string, error) {
	out := make(map[[16]byte]string, len(shares))
	if len(shares) == 0 {
		return out, nil
	}
	ids := make([][16]byte, 0, len(shares))
	for _, share := range shares {
		ids = append(ids, share.WorkflowGroupID)
	}
	groups, err := everyRow[workflowgroup.Row](ctx, ex, workflowgroup.New().Where(workflowgroup.ID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the shared units: %w", err)
	}
	for _, g := range groups {
		out[g.ID] = g.Name
	}
	return out, nil
}
