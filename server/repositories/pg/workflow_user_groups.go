package pg

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

// groupNamesChunk bounds how many ids one IN list carries. PostgreSQL takes
// at most 65,535 parameters in a statement, and a whole directory can be read
// at once.
const groupNamesChunk = 1000

// GroupNamesOf answers the teams each of the project's participants is in,
// by name and alphabetically.
//
// Two reads for any number of people, chunked, rather than one per person: a
// directory of four thousand is listed in one request. Only the project's
// own groups are named, so a membership row pointing elsewhere names nothing.
func (r *workflowUserRepository) GroupNamesOf(ctx context.Context, projectID uuid.UUID, participantIDs []uuid.UUID) (map[uuid.UUID][]string, error) {
	out := make(map[uuid.UUID][]string, len(participantIDs))
	if len(participantIDs) == 0 {
		return out, nil
	}
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	var memberships []workflowgroupmembership.Row
	for chunk := range slices.Chunk(participantIDs, groupNamesChunk) {
		ids := make([][16]byte, 0, len(chunk))
		for _, id := range chunk {
			ids = append(ids, id)
		}
		rows, err := everyRow[workflowgroupmembership.Row](ctx, ex,
			workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.In(ids...)))
		if err != nil {
			return nil, fmt.Errorf("could not read the participants' teams: %w", err)
		}
		memberships = append(memberships, rows...)
	}
	memberships = onlyHeld(memberships, time.Now())
	if len(memberships) == 0 {
		return out, nil
	}
	inProject, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return nil, err
	}
	groups, err := everyRow[workflowgroup.Row](ctx, ex, inProject)
	if err != nil {
		return nil, fmt.Errorf("could not read the project's teams: %w", err)
	}
	names := make(map[uuid.UUID]string, len(groups))
	for _, g := range groups {
		names[g.ID] = g.Name
	}
	for _, m := range memberships {
		if name, ok := names[m.WorkflowGroupID]; ok {
			out[m.WorkflowUserID] = append(out[m.WorkflowUserID], name)
		}
	}
	for id := range out {
		slices.Sort(out[id])
	}
	return out, nil
}

// SetGroups makes a participant's teams exactly the named ones, in one
// transaction: teams the project does not have yet are created, teams not
// named are left. A participant outside the project is not found.
func (r *workflowUserRepository) SetGroups(ctx context.Context, projectID, participantID uuid.UUID, names []string) (int, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return 0, err
	}
	created := 0
	err := r.conn.Transact(ctx, func(ctx context.Context) error {
		created = 0
		ex, err := r.conn.Executor(ctx)
		if err != nil {
			return err
		}
		people, err := resolveProjectPeople(ctx, ex, projectID)
		if err != nil {
			return err
		}
		_, found, err := people.people(workflowuser.New()).
			Where(workflowuser.ID.Eq(participantID)).
			One(ctx, ex)
		if err != nil {
			return fmt.Errorf("could not read the participant: %w", err)
		}
		if !found {
			return fmt.Errorf("%w: no such participant in this project", apierr.ErrNotFound)
		}

		wanted := make(map[uuid.UUID]struct{}, len(names))
		for _, name := range names {
			group, isNew, err := r.EnsureGroup(ctx, projectID, name)
			if err != nil {
				return err
			}
			if isNew {
				created++
			}
			wanted[group.ID] = struct{}{}
		}

		current, err := everyRow[workflowgroupmembership.Row](ctx, ex,
			workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.Eq(participantID)))
		if err != nil {
			return fmt.Errorf("could not read the participant's teams: %w", err)
		}
		// Only the groups this project can name are its to change: a person
		// is the organization's, and the groups another project made for
		// them are not this project's to take away.
		nameable, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
		if err != nil {
			return err
		}
		ours, err := everyRow[workflowgroup.Row](ctx, ex, nameable)
		if err != nil {
			return fmt.Errorf("could not read the project's teams: %w", err)
		}
		mine := make(map[[16]byte]bool, len(ours))
		for _, g := range ours {
			mine[g.ID] = true
		}
		for _, m := range current {
			if !mine[m.WorkflowGroupID] {
				continue
			}
			if _, keep := wanted[m.WorkflowGroupID]; keep {
				delete(wanted, m.WorkflowGroupID)
				continue
			}
			if err := workflowgroupmembership.Delete(ctx, ex, m.WorkflowUserID, m.WorkflowGroupID); err != nil && !errors.Is(err, runtime.ErrNoRow) {
				return fmt.Errorf("could not take the participant out of a team: %w", err)
			}
		}
		for groupID := range wanted {
			if err := r.AddToGroup(ctx, participantID, groupID); err != nil {
				return err
			}
		}
		// Leaving a shared unit ends the share it made; joining one is
		// AddToGroup's to share.
		return syncUnitSharesOf(ctx, ex, people.organization, participantID)
	})
	if err != nil {
		return 0, err
	}
	return created, nil
}
