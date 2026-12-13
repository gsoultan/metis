package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplegroup"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplescope"
	"github.com/gsoultan/metis/server/repositories/store/task"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

type projectPeopleScopeRepository struct {
	conn  *db.Conn
	scope *conn
}

// NewProjectPeopleScopeRepository returns the storm-backed store of which of
// an organization's people each project can give work to.
func NewProjectPeopleScopeRepository(c *db.Conn) contracts.ProjectPeopleScopeRepository {
	return &projectPeopleScopeRepository{conn: c, scope: &conn{conn: c}}
}

func (r *projectPeopleScopeRepository) Get(ctx context.Context, projectID uuid.UUID) (entities.PeopleScope, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return entities.PeopleScope{}, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return entities.PeopleScope{}, err
	}
	return readScope(ctx, ex, projectID)
}

// Impact compares who the project reaches now with who scope would reach,
// and with apply writes scope, all under one transaction: the counts an
// administrator is shown after a change are the ones the change made.
func (r *projectPeopleScopeRepository) Impact(ctx context.Context, projectID uuid.UUID, scope entities.PeopleScope, apply bool) (entities.PeopleScopeImpact, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return entities.PeopleScopeImpact{}, err
	}
	var impact entities.PeopleScopeImpact
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		organization, err := organizationOf(txCtx, ex, projectID)
		if err != nil {
			return err
		}
		if err := requireInOrganization(txCtx, ex, organization, scope); err != nil {
			return err
		}
		impact, err = scopeImpact(txCtx, ex, projectID, organization, scope)
		if err != nil || !apply {
			return err
		}
		if err := writeScope(txCtx, ex, projectID, scope); err != nil {
			return err
		}
		impact.Applied = true
		return nil
	})
	return impact, err
}

// requireInOrganization refuses a scope that names a group or person of
// another organization. Reads would ignore them anyway; refusing says so
// rather than storing a row that lets nobody in.
func requireInOrganization(ctx context.Context, ex runtime.Executor, organization [16]byte, scope entities.PeopleScope) error {
	if len(scope.Groups) > 0 {
		ids := asKeys(scope.Groups)
		n, err := workflowgroup.New().Where(workflowgroup.ID.In(ids...), workflowgroup.OrganizationID.Eq(organization)).Count(ctx, ex)
		if err != nil {
			return fmt.Errorf("could not check the groups: %w", err)
		}
		if int(n) != len(ids) {
			return apierr.Invalidf("a chosen group is not one of this organization's")
		}
	}
	if len(scope.People) > 0 {
		ids := asKeys(scope.People)
		n, err := workflowuser.New().Where(workflowuser.ID.In(ids...), workflowuser.OrganizationID.Eq(organization)).Count(ctx, ex)
		if err != nil {
			return fmt.Errorf("could not check the people: %w", err)
		}
		if int(n) != len(ids) {
			return apierr.Invalidf("a chosen person is not one of this organization's")
		}
	}
	return nil
}

// scopeImpact compares the people the project reaches now with the people
// scope would reach.
func scopeImpact(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, organization [16]byte, scope entities.PeopleScope) (entities.PeopleScopeImpact, error) {
	impact := entities.PeopleScopeImpact{Scope: scope, LeftOut: []entities.PersonRef{}}
	now, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return impact, err
	}
	next, err := resolveScope(ctx, ex, projectID, organization, scope)
	if err != nil {
		return impact, err
	}
	before, err := everyRow[workflowuser.Row](ctx, ex, now.people(workflowuser.New()))
	if err != nil {
		return impact, fmt.Errorf("could not read who the project reaches now: %w", err)
	}
	after, err := everyRow[workflowuser.Row](ctx, ex, next.people(workflowuser.New()))
	if err != nil {
		return impact, fmt.Errorf("could not read who the project would reach: %w", err)
	}
	impact.Before, impact.After = len(before), len(after)

	stays := make(map[[16]byte]bool, len(after))
	for _, p := range after {
		stays[p.ID] = true
	}
	was := make(map[[16]byte]bool, len(before))
	var leaving []workflowuser.Row
	for _, p := range before {
		was[p.ID] = true
		if !stays[p.ID] {
			leaving = append(leaving, p)
		}
	}
	for _, p := range after {
		if !was[p.ID] {
			impact.Added++
		}
	}
	impact.LeftOutCount = len(leaving)
	slices.SortFunc(leaving, func(a, b workflowuser.Row) int { return strings.Compare(a.Username, b.Username) })
	usernames := make([]string, 0, len(leaving))
	for i, p := range leaving {
		usernames = append(usernames, p.Username)
		if i < entities.MaxPeopleScopeLeftOut {
			impact.LeftOut = append(impact.LeftOut, entities.PersonRef{
				ID: p.ID, Username: p.Username, DisplayName: valueOr(p.DisplayName),
			})
		}
	}
	impact.OpenTasks, err = openTasksOf(ctx, ex, projectID, usernames)
	return impact, err
}

// openTasksOf counts the project's unfinished tasks assigned to any of the
// named people.
func openTasksOf(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, usernames []string) (int, error) {
	if len(usernames) == 0 {
		return 0, nil
	}
	n, err := task.New().Where(
		task.ProjectID.Eq(projectID),
		task.Assignee.In(usernames...),
		task.Status.NotIn(string(entities.TaskCompleted), string(entities.TaskCanceled)),
	).Count(ctx, ex)
	if err != nil {
		return 0, fmt.Errorf("could not count the tasks of the people left out: %w", err)
	}
	return int(n), nil
}

// writeScope replaces a project's stored scope with scope.
func writeScope(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, scope entities.PeopleScope) error {
	ins := projectpeoplescope.Create()
	ins.SetProjectID(projectID)
	ins.SetMode(scope.Mode)
	ins.OnConflictProjectID()
	if _, err := ins.Insert(ctx, ex); err != nil {
		return fmt.Errorf("could not save who the project can give work to: %w", err)
	}
	if _, err := projectpeoplegroup.New().Where(projectpeoplegroup.ProjectID.Eq(projectID)).DeleteAll(ctx, ex); err != nil {
		return fmt.Errorf("could not clear the project's groups: %w", err)
	}
	for _, g := range scope.Groups {
		ins := projectpeoplegroup.Create()
		ins.SetProjectID(projectID)
		ins.SetWorkflowGroupID(g)
		if _, err := ins.Insert(ctx, ex); err != nil {
			return fmt.Errorf("could not save the project's groups: %w", err)
		}
	}
	if _, err := projectpeoplemember.New().Where(projectpeoplemember.ProjectID.Eq(projectID)).DeleteAll(ctx, ex); err != nil {
		return fmt.Errorf("could not clear the project's people: %w", err)
	}
	for _, p := range scope.People {
		if err := keepInProject(ctx, ex, projectID, p); err != nil {
			return err
		}
	}
	return nil
}

// asKeys converts ids to the form the generated queries take.
func asKeys(ids []uuid.UUID) [][16]byte {
	keys := make([][16]byte, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id)
	}
	return keys
}
