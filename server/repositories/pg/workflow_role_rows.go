package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/workflowrole"
	"github.com/gsoultan/metis/server/repositories/store/workflowuserrole"
	"github.com/gsoultan/storm/v2/runtime"
)

// roleIDsNamed finds the organization's roles by name, refusing a name that
// is not one of them.
func roleIDsNamed(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, names []string) ([][16]byte, error) {
	roles, err := organizationRoles(ctx, ex, organizationID)
	if err != nil {
		return nil, err
	}
	byName := make(map[string][16]byte, len(roles))
	for _, role := range roles {
		byName[strings.ToLower(role.Name)] = role.ID
	}
	ids := make([][16]byte, 0, len(names))
	for _, name := range names {
		id, ok := byName[strings.ToLower(name)]
		if !ok {
			return nil, apierr.Invalidf("the organization has no role called %q; make it in People → Roles first", name)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// replaceHoldings takes away the person's roles of this organization and
// gives them ids. Roles another organization gave somebody it shares are
// that organization's, and are left alone. A role a directory gave that the
// person keeps stays the directory's, so the next sync can still take it.
func replaceHoldings(ctx context.Context, ex runtime.Executor, organizationID, personID uuid.UUID, ids [][16]byte) error {
	roles, err := organizationRoles(ctx, ex, organizationID)
	if err != nil {
		return err
	}
	fromDirectory := map[[16]byte]bool{}
	if len(roles) > 0 {
		own := make([][16]byte, 0, len(roles))
		for _, role := range roles {
			own = append(own, role.ID)
		}
		held, err := everyRow[workflowuserrole.Row](ctx, ex, workflowuserrole.New().Where(
			workflowuserrole.WorkflowUserID.Eq(personID),
			workflowuserrole.WorkflowRoleID.In(own...),
		))
		if err != nil {
			return fmt.Errorf("could not read the person's roles: %w", err)
		}
		for _, h := range held {
			fromDirectory[h.WorkflowRoleID] = h.FromDirectory
		}
		if _, err := workflowuserrole.New().Where(
			workflowuserrole.WorkflowUserID.Eq(personID),
			workflowuserrole.WorkflowRoleID.In(own...),
		).DeleteAll(ctx, ex); err != nil {
			return fmt.Errorf("could not take the person's roles away: %w", err)
		}
	}
	for _, id := range ids {
		ins := workflowuserrole.Create()
		ins.SetWorkflowUserID(personID)
		ins.SetWorkflowRoleID(id)
		ins.SetFromDirectory(fromDirectory[id])
		if _, err := ins.Insert(ctx, ex); err != nil {
			return fmt.Errorf("could not give the person a role: %w", err)
		}
	}
	return nil
}

// holdRoles locks the organization's row, which every change to its roles
// takes first.
func holdRoles(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID) error {
	if _, _, err := organization.New().Where(organization.ID.Eq(organizationID)).ForUpdate().One(ctx, ex); err != nil {
		return fmt.Errorf("could not hold the organization's roles: %w", err)
	}
	return nil
}

// refuseTakenRoleName refuses a name another of the organization's roles
// has. except is the role being renamed, which may keep its own name.
// refuseTakenRoleName refuses a name another of the organization's roles has,
// in any case: Approver and approver would read as one role in a rule.
func refuseTakenRoleName(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, name string, except uuid.UUID) error {
	roles, err := organizationRoles(ctx, ex, organizationID)
	if err != nil {
		return fmt.Errorf("could not check the role's name: %w", err)
	}
	for _, role := range roles {
		if strings.EqualFold(role.Name, name) && uuid.UUID(role.ID) != except {
			return apierr.Invalidf("the organization already has a role called %q", role.Name)
		}
	}
	return nil
}

// roleOf reads one of the organization's roles. Another organization's role
// is not found, the same as one that does not exist.
func roleOf(ctx context.Context, ex runtime.Executor, organizationID, roleID uuid.UUID) (workflowrole.Row, error) {
	row, found, err := workflowrole.New().
		Where(workflowrole.ID.Eq(roleID), workflowrole.OrganizationID.Eq(organizationID)).
		One(ctx, ex)
	if err != nil {
		return row, fmt.Errorf("could not read the role: %w", err)
	}
	if !found {
		return row, fmt.Errorf("%w: no such role in this organization", apierr.ErrNotFound)
	}
	return row, nil
}

func roleFrom(row workflowrole.Row, holders int) entities.WorkflowRole {
	return entities.WorkflowRole{ID: row.ID, Name: row.Name, Description: valueOr(row.Description), Holders: holders}
}

// refuseTooManyRoles keeps an organization's roles to a list a person picks
// from, and a rule reads, in one go.
func refuseTooManyRoles(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID) error {
	n, err := workflowrole.New().Where(workflowrole.OrganizationID.Eq(organizationID)).Count(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not count the organization's roles: %w", err)
	}
	if n >= entities.MaxRolesPerOrganization {
		return apierr.Invalidf("an organization keeps at most %d roles", entities.MaxRolesPerOrganization)
	}
	return nil
}
