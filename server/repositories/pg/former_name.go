package pg

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/formername"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

// formerNameOf reads the former name an organization keeps of that kind and
// name, if it keeps one.
func formerNameOf(ctx context.Context, ex runtime.Executor, organizationID [16]byte, kind, name string) (formername.Row, bool, error) {
	row, found, err := formername.New().
		Where(formername.OrganizationID.Eq(organizationID), formername.Kind.Eq(kind), formername.Name.Eq(name)).
		One(ctx, ex)
	if err != nil {
		return row, false, fmt.Errorf("could not read the former name %q: %w", name, err)
	}
	return row, found, nil
}

// ownerOf is the person or group a former name answers for.
func ownerOf(row formername.Row) [16]byte {
	if id, ok := row.WorkflowUserID.Get(); ok {
		return id
	}
	id, _ := row.WorkflowGroupID.Get()
	return id
}

// claimName clears the way for owner to be called name: a former name of
// its own is taken back, and one of somebody else's is refused, because the
// processes naming it mean them.
func claimName(ctx context.Context, ex runtime.Executor, organizationID [16]byte, kind, name string, owner [16]byte) error {
	row, found, err := formerNameOf(ctx, ex, organizationID, kind, name)
	if err != nil || !found {
		return err
	}
	if ownerOf(row) == owner {
		if err := formername.Delete(ctx, ex, row.ID); err != nil {
			return fmt.Errorf("could not take back the former name %q: %w", name, err)
		}
		return nil
	}
	current, err := currentNameOf(ctx, ex, row)
	if err != nil {
		return err
	}
	return apierr.Invalidf("%q is a former name of %s, and processes that name it still reach them; forget that former name first to give it to someone else", name, current)
}

// currentNameOf is what the owner of a former name is called now, for a
// message.
func currentNameOf(ctx context.Context, ex runtime.Executor, row formername.Row) (string, error) {
	if id, ok := row.WorkflowUserID.Get(); ok {
		person, found, err := workflowuser.New().Where(workflowuser.ID.Eq(id)).One(ctx, ex)
		if err != nil {
			return "", fmt.Errorf("could not read who had the name %q: %w", row.Name, err)
		}
		if found {
			return fmt.Sprintf("%q", person.Username), nil
		}
		return "somebody since deleted", nil
	}
	id, _ := row.WorkflowGroupID.Get()
	group, found, err := workflowgroup.New().Where(workflowgroup.ID.Eq(id)).One(ctx, ex)
	if err != nil {
		return "", fmt.Errorf("could not read which unit had the name %q: %w", row.Name, err)
	}
	if found {
		return fmt.Sprintf("the unit %q", group.Name), nil
	}
	return "a unit since deleted", nil
}

// keepFormerName records name as what owner was called before a rename. A
// former name of somebody since deleted is taken over: it answers for nobody.
func keepFormerName(ctx context.Context, ex runtime.Executor, organizationID [16]byte, kind, name string, owner [16]byte) error {
	ins := formername.Create()
	ins.SetOrganizationID(organizationID)
	ins.SetKind(kind)
	ins.SetName(name)
	if kind == entities.FormerNamePerson {
		ins.SetWorkflowUserID(owner)
		ins.SetWorkflowGroupIDNull()
	} else {
		ins.SetWorkflowGroupID(owner)
		ins.SetWorkflowUserIDNull()
	}
	ins.OnConflictOrganizationIDKindName()
	if _, err := ins.Insert(ctx, ex); err != nil {
		return fmt.Errorf("could not keep the former name %q: %w", name, err)
	}
	return nil
}

// formerNamesOf answers the former names of an organization's people or
// groups, by owner and alphabetically.
func formerNamesOf(ctx context.Context, ex runtime.Executor, organizationID [16]byte, kind string, owners [][16]byte) (map[[16]byte][]string, error) {
	out := map[[16]byte][]string{}
	if len(owners) == 0 {
		return out, nil
	}
	q := formername.New().Where(formername.OrganizationID.Eq(organizationID), formername.Kind.Eq(kind))
	if kind == entities.FormerNamePerson {
		q = q.Where(formername.WorkflowUserID.In(owners...))
	} else {
		q = q.Where(formername.WorkflowGroupID.In(owners...))
	}
	rows, err := everyRow[formername.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not read former names: %w", err)
	}
	for _, row := range rows {
		owner := ownerOf(row)
		out[owner] = append(out[owner], row.Name)
	}
	for owner := range out {
		slices.Sort(out[owner])
	}
	return out, nil
}

// forgetFormerName lets one of owner's former names go, so it answers for
// nobody and somebody else can be given it.
func forgetFormerName(ctx context.Context, ex runtime.Executor, organizationID [16]byte, kind string, owner uuid.UUID, name string) error {
	row, found, err := formerNameOf(ctx, ex, organizationID, kind, name)
	if err != nil {
		return err
	}
	if !found || ownerOf(row) != owner {
		return fmt.Errorf("%w: no such former name", apierr.ErrNotFound)
	}
	if err := formername.Delete(ctx, ex, row.ID); err != nil {
		return fmt.Errorf("could not forget the former name %q: %w", name, err)
	}
	return nil
}
