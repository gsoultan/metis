package pg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/formername"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

type formerNameRepository struct {
	conn  *db.Conn
	scope *conn
}

// NewFormerNameRepository returns the storm-backed store of former names.
func NewFormerNameRepository(c *db.Conn) contracts.FormerNameRepository {
	return &formerNameRepository{conn: c, scope: &conn{conn: c}}
}

// CurrentNames is one read of the former names asked about, which is all a
// task naming nobody renamed costs; the rarer names that are former names
// then cost one read each of who has them now.
func (r *formerNameRepository) CurrentNames(ctx context.Context, projectID uuid.UUID, kind string, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	if kind != entities.FormerNamePerson && kind != entities.FormerNameGroup {
		return nil, fmt.Errorf("no former names of kind %q", kind)
	}
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	rows, err := formername.New().
		Where(formername.OrganizationID.Eq(organization), formername.Kind.Eq(kind), formername.Name.In(names...)).
		All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read former names: %w", err)
	}
	for _, row := range rows {
		current, ok, err := r.currentName(ctx, ex, projectID, kind, row)
		if err != nil {
			return nil, err
		}
		if ok {
			out[row.Name] = current
		}
	}
	return out, nil
}

// currentName is what the owner of a former name is called now, when the
// project can give them work and nobody the project reaches has the name
// itself.
func (r *formerNameRepository) currentName(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, kind string, row formername.Row) (string, bool, error) {
	if kind == entities.FormerNameGroup {
		return currentGroupName(ctx, ex, projectID, row)
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return "", false, err
	}
	taken, err := people.reachable(workflowuser.New()).Where(workflowuser.Username.Eq(row.Name)).Exists(ctx, ex)
	if err != nil || taken {
		return "", false, err
	}
	owner, _ := row.WorkflowUserID.Get()
	person, found, err := people.reachable(workflowuser.New()).Where(workflowuser.ID.Eq(owner)).One(ctx, ex)
	if err != nil {
		return "", false, fmt.Errorf("could not read who was called %q: %w", row.Name, err)
	}
	return person.Username, found, nil
}

func currentGroupName(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, row formername.Row) (string, bool, error) {
	nameable, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return "", false, err
	}
	taken, err := nameable.Where(workflowgroup.Name.Eq(row.Name)).Exists(ctx, ex)
	if err != nil || taken {
		return "", false, err
	}
	nameable, err = projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return "", false, err
	}
	owner, _ := row.WorkflowGroupID.Get()
	group, found, err := nameable.Where(workflowgroup.ID.Eq(owner)).One(ctx, ex)
	if err != nil {
		return "", false, fmt.Errorf("could not read which unit was called %q: %w", row.Name, err)
	}
	return group.Name, found, nil
}

func (r *formerNameRepository) Forget(ctx context.Context, organizationID, ownerID uuid.UUID, kind, name string) error {
	if kind != entities.FormerNamePerson && kind != entities.FormerNameGroup {
		return apierr.Invalidf("no former names of kind %q", kind)
	}
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	return forgetFormerName(ctx, ex, organizationID, kind, ownerID, name)
}
