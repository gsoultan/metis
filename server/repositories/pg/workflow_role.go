package pg

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/workflowrole"
	"github.com/gsoultan/metis/server/repositories/store/workflowuserrole"
	"github.com/gsoultan/storm/v2/runtime"
)

type workflowRoleRepository struct {
	conn  *db.Conn
	scope *conn
}

// NewWorkflowRoleRepository returns the storm-backed store of an
// organization's roles and who holds them.
func NewWorkflowRoleRepository(c *db.Conn) contracts.WorkflowRoleRepository {
	return &workflowRoleRepository{conn: c, scope: &conn{conn: c}}
}

func (r *workflowRoleRepository) ListRoles(ctx context.Context, organizationID uuid.UUID) ([]entities.WorkflowRole, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := organizationRoles(ctx, ex, organizationID)
	if err != nil {
		return nil, err
	}
	holders, err := holdersOf(ctx, ex, roles)
	if err != nil {
		return nil, err
	}
	out := make([]entities.WorkflowRole, 0, len(roles))
	for _, role := range roles {
		out = append(out, roleFrom(role, holders[role.ID]))
	}
	return out, nil
}

// holdersOf counts the people who hold each role, in one read.
func holdersOf(ctx context.Context, ex runtime.Executor, roles []workflowrole.Row) (map[[16]byte]int, error) {
	out := map[[16]byte]int{}
	if len(roles) == 0 {
		return out, nil
	}
	ids := make([][16]byte, 0, len(roles))
	for _, role := range roles {
		ids = append(ids, role.ID)
	}
	held, err := everyRow[workflowuserrole.Row](ctx, ex, workflowuserrole.New().Where(workflowuserrole.WorkflowRoleID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not count who holds the roles: %w", err)
	}
	for _, h := range held {
		out[h.WorkflowRoleID]++
	}
	return out, nil
}

// CreateRole holds the organization's row while it checks the name, so two
// creates of one name at once cannot both pass.
func (r *workflowRoleRepository) CreateRole(ctx context.Context, organizationID uuid.UUID, name, description string) (entities.WorkflowRole, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.WorkflowRole{}, err
	}
	var created entities.WorkflowRole
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if err := holdRoles(txCtx, ex, organizationID); err != nil {
			return err
		}
		if err := refuseTakenRoleName(txCtx, ex, organizationID, name, uuid.Nil); err != nil {
			return err
		}
		if err := refuseTooManyRoles(txCtx, ex, organizationID); err != nil {
			return err
		}
		ins := workflowrole.Create()
		ins.SetOrganizationID(organizationID)
		ins.SetName(name)
		setOrNullString(ins.SetDescription, ins.SetDescriptionNull, description)
		row, err := ins.Insert(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not create the role: %w", err)
		}
		created = roleFrom(row, 0)
		return nil
	})
	return created, err
}

func (r *workflowRoleRepository) ChangeRole(ctx context.Context, organizationID, roleID uuid.UUID, change entities.RoleChange) (entities.WorkflowRole, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.WorkflowRole{}, err
	}
	var changed entities.WorkflowRole
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if err := holdRoles(txCtx, ex, organizationID); err != nil {
			return err
		}
		if _, err := roleOf(txCtx, ex, organizationID, roleID); err != nil {
			return err
		}
		var m workflowrole.Mut
		if change.Name != nil {
			if err := refuseTakenRoleName(txCtx, ex, organizationID, *change.Name, roleID); err != nil {
				return err
			}
			m.SetName(*change.Name)
		}
		if change.Description != nil {
			setOrNullString(m.SetDescription, m.SetDescriptionNull, *change.Description)
		}
		m.SetUpdatedAtNow()
		if _, err := workflowrole.New().Where(workflowrole.ID.Eq(roleID)).UpdateAll(txCtx, ex, m); err != nil {
			return fmt.Errorf("could not change the role: %w", err)
		}
		row, err := roleOf(txCtx, ex, organizationID, roleID)
		if err != nil {
			return err
		}
		holders, err := holdersOf(txCtx, ex, []workflowrole.Row{row})
		if err != nil {
			return err
		}
		changed = roleFrom(row, holders[row.ID])
		return nil
	})
	return changed, err
}

func (r *workflowRoleRepository) DeleteRole(ctx context.Context, organizationID, roleID uuid.UUID) error {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	if _, err := roleOf(ctx, ex, organizationID, roleID); err != nil {
		return err
	}
	// Who holds it goes with it: the holdings cascade.
	if err := workflowrole.Delete(ctx, ex, roleID); err != nil {
		return fmt.Errorf("could not delete the role: %w", err)
	}
	return nil
}

// SetPersonRoles replaces what a person holds in one transaction, so a reader
// sees either the roles before or the roles after, never a person part way.
func (r *workflowRoleRepository) SetPersonRoles(ctx context.Context, organizationID, personID uuid.UUID, names []string) ([]string, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	var held []string
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		n, err := countOfOrganization(txCtx, ex, organizationID, [][16]byte{personID})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: no such person in this organization", apierr.ErrNotFound)
		}
		ids, err := roleIDsNamed(txCtx, ex, organizationID, names)
		if err != nil {
			return err
		}
		if err := replaceHoldings(txCtx, ex, organizationID, personID, ids); err != nil {
			return err
		}
		held = slices.Sorted(slices.Values(names))
		return nil
	})
	return held, err
}
