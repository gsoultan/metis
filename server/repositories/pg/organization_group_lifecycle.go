package pg

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplegroup"
	"github.com/gsoultan/metis/server/repositories/store/task"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/storm/v2/runtime"
)

// Create makes a group at the organization level: it belongs to no one
// project, and every project of the organization can name it.
//
// A process finds a group by name, so the name must not be one any of the
// organization's groups already has, in a project or not: two groups
// answering one name would split who gets the work. The organization's row is
// held while checking, so two creates of the same name at once cannot both
// pass.
func (r *organizationGroupRepository) Create(ctx context.Context, organizationID uuid.UUID, group entities.NewGroup) (entities.OrganizationGroup, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.OrganizationGroup{}, err
	}
	var created entities.OrganizationGroup
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if _, _, err := organization.New().Where(organization.ID.Eq(organizationID)).ForUpdate().One(txCtx, ex); err != nil {
			return fmt.Errorf("could not hold the organization's groups: %w", err)
		}
		taken, err := workflowgroup.New().
			Where(workflowgroup.OrganizationID.Eq(organizationID), workflowgroup.Name.Eq(group.Name)).
			Exists(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not check the group's name: %w", err)
		}
		if taken {
			return apierr.Invalidf("the organization already has a group called %q", group.Name)
		}
		if err := claimName(txCtx, ex, organizationID, entities.FormerNameGroup, group.Name, [16]byte{}); err != nil {
			return err
		}
		ins := workflowgroup.Create()
		ins.SetOrganizationID(organizationID)
		ins.SetName(group.Name)
		if group.Description != "" {
			ins.SetDescription(group.Description)
		}
		row, err := ins.Insert(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not create the group: %w", err)
		}
		// Kind and parent go through the same checks as a change, so a new
		// group cannot be put somewhere a move could not put it.
		if group.Kind != "" || group.Parent != nil {
			kind := group.Kind
			change := entities.GroupChange{Parent: group.Parent}
			if kind != "" {
				change.Kind = &kind
			}
			var m workflowgroup.Mut
			if err := applyGroupChange(txCtx, ex, organizationID, row.ID, change, &m); err != nil {
				return err
			}
			if _, err := workflowgroup.New().Where(workflowgroup.ID.Eq(row.ID)).UpdateAll(txCtx, ex, m); err != nil {
				return fmt.Errorf("could not place the group: %w", err)
			}
		}
		made, err := groupOf(txCtx, ex, organizationID, row.ID)
		if err != nil {
			return err
		}
		created = organizationGroupFrom(made, nil, nil)
		return nil
	})
	return created, err
}

// Delete removes one of the organization's groups.
//
// It is refused while a project gives work to the group through its people
// scope, or while a task nobody has claimed yet is offered to it: deleting it
// then would quietly take people out of a project, or leave work nobody can
// pick up. The groups inside it move up to where it was, rather than
// disappearing with it, and its memberships end.
func (r *organizationGroupRepository) Delete(ctx context.Context, organizationID, groupID uuid.UUID) error {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if _, _, err := organization.New().Where(organization.ID.Eq(organizationID)).ForUpdate().One(txCtx, ex); err != nil {
			return fmt.Errorf("could not hold the organization's groups: %w", err)
		}
		group, err := groupOf(txCtx, ex, organizationID, groupID)
		if err != nil {
			return err
		}
		scoped, err := projectpeoplegroup.New().Where(projectpeoplegroup.WorkflowGroupID.Eq(groupID)).Count(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not check the projects that use the group: %w", err)
		}
		if scoped > 0 {
			return apierr.Invalidf("%d project(s) give work to %q through their people scope; take it out of them first", scoped, group.Name)
		}
		waiting, err := unclaimedTasksOfferedTo(txCtx, ex, organizationID, group)
		if err != nil {
			return err
		}
		if waiting > 0 {
			return apierr.Invalidf("%d task(s) waiting to be claimed are offered to %q; deleting it would leave them with nobody to pick them up", waiting, group.Name)
		}

		up := workflowgroup.Mut{}
		if parent, ok := group.ParentID.Get(); ok {
			up.SetParentID(parent)
		} else {
			up.SetParentIDNull()
		}
		up.SetUpdatedAtNow()
		if _, err := workflowgroup.New().Where(workflowgroup.ParentID.Eq(groupID)).UpdateAll(txCtx, ex, up); err != nil {
			return fmt.Errorf("could not move the groups inside it up: %w", err)
		}
		if _, err := workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowGroupID.Eq(groupID)).DeleteAll(txCtx, ex); err != nil {
			return fmt.Errorf("could not end the group's memberships: %w", err)
		}
		if err := workflowgroup.Delete(txCtx, ex, groupID); err != nil {
			return fmt.Errorf("could not delete the group: %w", err)
		}
		return endSharesOfUnit(txCtx, ex, organizationID, groupID)
	})
}

// projectsNaming is the projects that can name a group: the one it was made
// in, or every project of the organization for a group made for all of them.
func projectsNaming(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, group workflowgroup.Row) ([][16]byte, error) {
	if p, ok := group.ProjectID.Get(); ok {
		return [][16]byte{p}, nil
	}
	rows, err := everyRow[project.Row](ctx, ex, project.New().Where(project.OrganizationID.Eq(organizationID)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's projects: %w", err)
	}
	projects := make([][16]byte, 0, len(rows))
	for _, p := range rows {
		projects = append(projects, p.ID)
	}
	return projects, nil
}

// unclaimedTasksOfferedTo counts the tasks nobody has claimed that are
// offered to a group, by name or id, in the projects that can name it.
func unclaimedTasksOfferedTo(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, group workflowgroup.Row) (int64, error) {
	projects, err := projectsNaming(ctx, ex, organizationID, group)
	if err != nil || len(projects) == 0 {
		return 0, err
	}
	patterns := []string{
		"%" + likeEscaper.Replace(quoted(group.Name)) + "%",
		"%" + likeEscaper.Replace(quoted(strings.ToLower(uuid.UUID(group.ID).String()))) + "%",
	}
	n, err := task.New().Where(
		task.ProjectID.In(projects...),
		task.Status.Eq(string(models.TaskUnclaimed)),
		task.Assignee.IsNullOrEmpty(),
		task.CandidateGroups.TextLikeAny(patterns...),
	).Count(ctx, ex)
	if err != nil {
		return 0, fmt.Errorf("could not check the tasks offered to the group: %w", err)
	}
	return n, nil
}
