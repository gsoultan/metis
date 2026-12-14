package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplescope"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

// RemoveFromProject takes somebody out of one project.
//
// A person is the organization's, and more than one project can give them
// work, so removing them from one project is not deleting them. They come off
// this project's list, and the row is only marked deleted when no other
// project still reaches them: by its list, by a group it chose, or because it
// gives work to everyone in the organization.
//
// A project that reaches them through its groups or through everyone cannot
// take them out by removing them; that is what its people scope says, and the
// caller is told to change the scope rather than seeing them come back on the
// next read.
//
// The person's row is locked first, so two projects removing the same person
// at once cannot each see the other still holding them and leave a person
// nobody can reach.
func (r *workflowUserRepository) RemoveFromProject(ctx context.Context, projectID, id uuid.UUID) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		person, found, err := workflowuser.New().Where(workflowuser.ID.Eq(id)).ForUpdate().One(txCtx, ex)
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

		if _, err := projectpeoplemember.New().
			Where(projectpeoplemember.ProjectID.Eq(projectID), projectpeoplemember.WorkflowUserID.Eq(id)).
			DeleteAll(txCtx, ex); err != nil {
			return fmt.Errorf("could not take the participant off the project's list: %w", err)
		}

		elsewhere, err := reachedElsewhere(txCtx, ex, projectID, person)
		if err != nil {
			return err
		}
		if !elsewhere {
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
	ok, err := people.people(workflowuser.New()).Where(workflowuser.ID.Eq(personID)).Exists(ctx, ex)
	if err != nil {
		return false, fmt.Errorf("could not check who the project reaches: %w", err)
	}
	return ok, nil
}

// reachedElsewhere reports whether any project other than this one can still
// give work to the person.
//
// A person with no organization yet is only ever their own project's, so for
// them nothing else counts.
func reachedElsewhere(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, person workflowuser.Row) (bool, error) {
	organization, ok := person.OrganizationID.Get()
	if !ok {
		return false, nil
	}
	listed, err := projectpeoplemember.New().
		Where(projectpeoplemember.WorkflowUserID.Eq(person.ID), projectpeoplemember.ProjectID.NotEq(projectID)).
		Exists(ctx, ex)
	if err != nil {
		return false, fmt.Errorf("could not check the other projects' lists: %w", err)
	}
	if listed {
		return true, nil
	}
	// Only a project that gives work to everyone or to groups can reach
	// somebody it does not list.
	wide, err := everyRow[projectpeoplescope.Row](ctx, ex, projectpeoplescope.New().Where(
		projectpeoplescope.ProjectID.NotEq(projectID),
		projectpeoplescope.Mode.In(scopeEveryone, scopeGroups),
	))
	if err != nil {
		return false, fmt.Errorf("could not read the other projects' people scopes: %w", err)
	}
	for _, scope := range wide {
		org, err := organizationOf(ctx, ex, scope.ProjectID)
		if errors.Is(err, apierr.ErrNotFound) {
			// A deleted project reaches nobody.
			continue
		}
		if err != nil {
			return false, err
		}
		if org != organization {
			continue
		}
		reaches, err := projectReaches(ctx, ex, scope.ProjectID, person.ID)
		if err != nil {
			return false, err
		}
		if reaches {
			return true, nil
		}
	}
	return false, nil
}
