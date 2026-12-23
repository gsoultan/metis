package pg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

// RemoveFromProject takes somebody out of one project.
//
// A person is the organization's, not a project's, so removing them from a
// project never deletes them: they come off this project's list and stay in
// the organization's People, for the other projects that reach them and for
// any project that picks them later. Deleting a person is the organization's
// call, through DeletePerson on its groups.
//
// A project that reaches them through its groups or through everyone cannot
// take them out by removing them; that is what its people scope says, and the
// caller is told to change the scope rather than seeing them come back on the
// next read.
//
// A person with no organization yet, written by a replica of the release
// before, is only ever their own project's, so removing them there marks
// their row deleted as removal always did.
func (r *workflowUserRepository) RemoveFromProject(ctx context.Context, projectID, id uuid.UUID) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		person, found, err := workflowuser.New().Where(workflowuser.ID.Eq(id)).One(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not read the participant: %w", err)
		}
		reaches, err := projectReaches(txCtx, ex, projectID, id)
		if err != nil {
			return err
		}
		if !found || !reaches {
			// Not found rather than refused: from this caller's point of view
			// there is no such participant, which is also the honest answer
			// when there is one and they belong to somebody else.
			return fmt.Errorf("%w: no such participant in this project", apierr.ErrNotFound)
		}

		if _, ok := person.OrganizationID.Get(); !ok {
			// The generated Delete marks the row. The key is declared across
			// the deleted rows, so the marked row goes on holding this
			// project's spelling of their username — which is what makes a
			// later import reinstate them rather than create a second person
			// with the same name and none of their history.
			if err := workflowuser.Delete(txCtx, ex, id); err != nil {
				return fmt.Errorf("could not remove the participant: %w", err)
			}
			return nil
		}

		if _, err := projectpeoplemember.New().
			Where(projectpeoplemember.ProjectID.Eq(projectID), projectpeoplemember.WorkflowUserID.Eq(id)).
			DeleteAll(txCtx, ex); err != nil {
			return fmt.Errorf("could not take the participant off the project's list: %w", err)
		}
		still, err := projectReaches(txCtx, ex, projectID, id)
		if err != nil {
			return err
		}
		if still {
			return apierr.Invalidf("this project gives work to %s through its people scope, not its list; change who the project can give work to in order to take them out", person.Username)
		}
		return nil
	})
}

// projectReaches reports whether a project can give work to a person now.
func projectReaches(ctx context.Context, ex runtime.Executor, projectID, personID uuid.UUID) (bool, error) {
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return false, err
	}
	ok, err := people.reachable(workflowuser.New()).Where(workflowuser.ID.Eq(personID)).Exists(ctx, ex)
	if err != nil {
		return false, fmt.Errorf("could not check who the project reaches: %w", err)
	}
	return ok, nil
}
