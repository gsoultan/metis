package pg

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

// sharedNamed finds the person another organization shares with the
// organization, accepted, whose username is the participant's.
//
// Accepting a share is refused while the organization uses the name, so
// there is at most one. Most organizations accept no share at all, and then
// this is one indexed read.
func sharedNamed(ctx context.Context, ex runtime.Executor, organization [16]byte, username string) (workflowuser.Row, bool, error) {
	shared, err := acceptedShares(ctx, ex, organization)
	if err != nil || len(shared) == 0 {
		return workflowuser.Row{}, false, err
	}
	row, found, err := workflowuser.New().
		Where(workflowuser.ID.In(sharedPeople(shared)...), workflowuser.Username.Eq(username)).
		One(ctx, ex)
	if err != nil {
		return workflowuser.Row{}, false, fmt.Errorf("could not look for %q among the people shared with the organization: %w", username, err)
	}
	return row, found, nil
}

// linkShared puts somebody another organization shares with this one on the
// project's list, as the write of a participant of their username.
//
// Nothing else the participant carries is written. Their name, email,
// external ID and whether they are active are their home organization's, and
// their fields there are its fields, not this organization's.
func (r *workflowUserRepository) linkShared(ctx context.Context, participant entities.WorkflowUser, shared workflowuser.Row) error {
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		return keepInProject(txCtx, ex, participant.Project.ID, shared.ID)
	})
}
