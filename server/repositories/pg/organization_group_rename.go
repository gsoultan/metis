package pg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/task"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/storm/v2/runtime"
)

// renameGroup gives a group a new name and keeps the old one as a former
// name, so every process naming it still offers the group its work. The open
// tasks offered to the old name are offered to the new one, in the same
// transaction: they are what the inbox reads, and a rename that left them
// behind would hide them from the group.
//
// Run with the organization's row held, so two renames to one name cannot
// both pass the check.
func renameGroup(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, group workflowgroup.Row, to string, m *workflowgroup.Mut) error {
	from := group.Name
	if to == from {
		return nil
	}
	taken, err := workflowgroup.New().
		Where(workflowgroup.OrganizationID.Eq(organizationID), workflowgroup.Name.Eq(to), workflowgroup.ID.NotEq(group.ID)).
		Exists(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not check the unit's new name: %w", err)
	}
	if taken {
		return apierr.Invalidf("the organization already has a unit called %q", to)
	}
	if err := claimName(ctx, ex, organizationID, entities.FormerNameGroup, to, group.ID); err != nil {
		return err
	}
	if err := keepFormerName(ctx, ex, organizationID, entities.FormerNameGroup, from, group.ID); err != nil {
		return err
	}
	if _, err := moveGroupTasks(ctx, ex, organizationID, group, to); err != nil {
		return err
	}
	m.SetName(to)
	return nil
}

// moveGroupTasks offers the open tasks offered to a group's name to its new
// name instead. Completed tasks keep the name they were offered under,
// because that is what happened.
func moveGroupTasks(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, group workflowgroup.Row, to string) (int, error) {
	projects, err := projectsNaming(ctx, ex, organizationID, group)
	if err != nil || len(projects) == 0 {
		return 0, err
	}
	rows, err := task.New().Where(
		task.ProjectID.In(projects...),
		task.Status.In(openTaskStatuses...),
		task.CandidateGroups.TextLikeAny("%"+likeEscaper.Replace(quoted(group.Name))+"%"),
	).All(ctx, ex, nil)
	if err != nil {
		return 0, fmt.Errorf("could not read the open tasks offered to %q: %w", group.Name, err)
	}
	moved := 0
	for _, row := range rows {
		groups, replaced, err := replaceCandidate(row.CandidateGroups, group.Name, to)
		if err != nil {
			return moved, fmt.Errorf("could not read task %s's candidate units: %w", uuid.UUID(row.ID), err)
		}
		if !replaced {
			continue
		}
		mut := task.Mutate(row)
		mut.SetCandidateGroups(groups)
		if err := mut.Update(ctx, ex); err != nil {
			return moved, fmt.Errorf("could not offer task %s to %q: %w", uuid.UUID(row.ID), to, err)
		}
		moved++
	}
	return moved, nil
}
