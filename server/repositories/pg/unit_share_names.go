package pg

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

// takenNames is the usernames each receiving organization already uses,
// read once per organization in a sync rather than once per person.
type takenNames map[[16]byte]map[string]bool

// free reports whether the organization has nobody else of the person's
// username. A task names who does it by username, so two of one name would
// leave it to chance which one is meant.
func (t takenNames) free(ctx context.Context, ex runtime.Executor, to [16]byte, person workflowuser.Row) (bool, error) {
	taken, ok := t[to]
	if !ok {
		var err error
		if taken, err = usernamesOf(ctx, ex, to); err != nil {
			return false, err
		}
		t[to] = taken
	}
	return !taken[person.Username], nil
}

func (t takenNames) take(to [16]byte, username string) { t[to][username] = true }

// usernamesOf is every username the organization uses: its own people's and
// those of the people others share with it that it accepted.
func usernamesOf(ctx context.Context, ex runtime.Executor, organizationID [16]byte) (map[string]bool, error) {
	shared, err := acceptedShares(ctx, ex, organizationID)
	if err != nil {
		return nil, err
	}
	q := workflowuser.New().Where(workflowuser.OrganizationID.Eq(organizationID))
	if len(shared) > 0 {
		q = workflowuser.New().AnyOf(
			workflowuser.And(workflowuser.OrganizationID.Eq(organizationID)),
			workflowuser.And(workflowuser.ID.In(sharedPeople(shared)...)),
		)
	}
	rows, err := everyRow[workflowuser.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's usernames: %w", err)
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		out[row.Username] = true
	}
	return out, nil
}
