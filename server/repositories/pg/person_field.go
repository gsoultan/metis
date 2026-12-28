package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/personfield"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

type personFieldRepository struct {
	conn *db.Conn
	// scope answers whether a project or an organization is the caller's,
	// asked before every read and write that names one.
	scope *conn
}

// NewPersonFieldRepository returns the storm-backed store of the fields an
// organization keeps about its people.
func NewPersonFieldRepository(c *db.Conn) contracts.PersonFieldRepository {
	return &personFieldRepository{conn: c, scope: &conn{conn: c}}
}

func (r *personFieldRepository) ListByProject(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error) {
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
	return listFields(ctx, ex, organization)
}

func (r *personFieldRepository) ListByOrganization(ctx context.Context, organizationID uuid.UUID) ([]entities.PersonField, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	return listFields(ctx, ex, organizationID)
}

// listFields is an organization's fields in the order they are shown. An
// organization has at most a few dozen, well inside one read.
func listFields(ctx context.Context, ex runtime.Executor, organization [16]byte) ([]entities.PersonField, error) {
	rows, err := personfield.New().
		Where(personfield.OrganizationID.Eq(organization)).
		Order(personfield.Position.Asc(), personfield.Key.Asc()).
		All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not list the organization's person fields: %w", err)
	}
	out := make([]entities.PersonField, 0, len(rows))
	for _, row := range rows {
		field, err := personFieldFrom(row)
		if err != nil {
			return nil, err
		}
		out = append(out, field)
	}
	return out, nil
}

// Save writes a field into the organization it names, or into the
// organization of the project it names, which it is then recorded as made
// in. A field the organization already has under the key is changed, and
// keeps the project it was made in.
func (r *personFieldRepository) Save(ctx context.Context, field entities.PersonField) (entities.PersonField, error) {
	var project *uuid.UUID
	switch {
	case field.Project != nil && field.Project.ID != uuid.Nil:
		if err := r.scope.requireProjectInTenant(ctx, field.Project.ID); err != nil {
			return entities.PersonField{}, err
		}
		project = &field.Project.ID
	case field.OrganizationID != uuid.Nil:
		if err := r.scope.requireOwnOrganization(ctx, field.OrganizationID); err != nil {
			return entities.PersonField{}, err
		}
	default:
		return entities.PersonField{}, apierr.Invalidf("a person field belongs to an organization")
	}
	options, err := json.Marshal(nonNil(field.Options))
	if err != nil {
		return entities.PersonField{}, fmt.Errorf("could not encode the options of %q: %w", field.Key, err)
	}
	visibility, err := json.Marshal(field.Visibility)
	if err != nil {
		return entities.PersonField{}, fmt.Errorf("could not encode who may read %q: %w", field.Key, err)
	}
	var saved entities.PersonField
	err = r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		organization := [16]byte(field.OrganizationID)
		if project != nil {
			if organization, err = organizationOf(txCtx, ex, *project); err != nil {
				return err
			}
		}
		existing, found, err := personfield.New().
			Where(personfield.OrganizationID.Eq(organization), personfield.Key.Eq(field.Key)).
			ForNoKeyUpdate().
			One(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not read the person field %q: %w", field.Key, err)
		}
		if found {
			mut := personfield.Mutate(existing)
			mut.SetLabel(field.Label)
			mut.SetKind(field.Kind)
			mut.SetOptions(options)
			mut.SetPosition(int64(field.Position))
			mut.SetVisibility(visibility)
			mut.SetUpdatedAtNow()
			if err := mut.Update(txCtx, ex); err != nil {
				return fmt.Errorf("could not save the person field %q: %w", field.Key, err)
			}
			row, _, err := personfield.New().Where(personfield.ID.Eq(existing.ID)).One(txCtx, ex)
			if err != nil {
				return fmt.Errorf("could not read back the person field %q: %w", field.Key, err)
			}
			saved, err = personFieldFrom(row)
			return err
		}
		ins := personfield.Create()
		if project != nil {
			ins.SetProjectID(*project)
		}
		ins.SetOrganizationID(organization)
		ins.SetKey(field.Key)
		ins.SetLabel(field.Label)
		ins.SetKind(field.Kind)
		ins.SetOptions(options)
		ins.SetPosition(int64(field.Position))
		ins.SetVisibility(visibility)
		// Two saves of one new key at once: the second changes what the
		// first made, as it would have had it come a moment later.
		ins.OnConflictOrganizationIDKey()
		row, err := ins.Insert(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not save the person field %q: %w", field.Key, err)
		}
		saved, err = personFieldFrom(row)
		return err
	})
	return saved, err
}

func (r *personFieldRepository) DeleteInProject(ctx context.Context, projectID uuid.UUID, key string) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		organization, err := organizationOf(txCtx, ex, projectID)
		if err != nil {
			return err
		}
		return deleteField(txCtx, ex, organization, key)
	})
}

func (r *personFieldRepository) DeleteInOrganization(ctx context.Context, organizationID uuid.UUID, key string) error {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		return deleteField(txCtx, ex, organizationID, key)
	})
}

// deleteField removes an organization's field and everybody's value for it,
// in the caller's transaction: a field gone with values left behind would be
// values nobody can see or clear, and a value cleared with the field still
// there would be a person quietly no longer matching a rule.
//
// Everybody is the organization's own people and the people other
// organizations share with it, whose values it keeps on their shares. A
// shared person's home keeps the values it gave them, under fields of its
// own.
func deleteField(ctx context.Context, ex runtime.Executor, organization [16]byte, key string) error {
	row, found, err := personfield.New().
		Where(personfield.OrganizationID.Eq(organization), personfield.Key.Eq(key)).
		One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the person field %q: %w", key, err)
	}
	if !found {
		return fmt.Errorf("%w: this organization has no person field %q", apierr.ErrNotFound, key)
	}
	people, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().
		Where(workflowuser.OrganizationID.Eq(organization), workflowuser.Fields.HasAnyKey(key)).
		ForNoKeyUpdate().
		Order(workflowuser.ID.Asc()))
	if err != nil {
		return fmt.Errorf("could not find who has %q: %w", key, err)
	}
	for _, person := range people {
		current, err := participantFieldsOf(person.Fields)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(personfields.Merge(current, map[string]string{key: ""}))
		if err != nil {
			return fmt.Errorf("could not encode the participant's fields: %w", err)
		}
		mut := workflowuser.Mutate(person)
		mut.SetFields(encoded)
		if err := mut.Update(ctx, ex); err != nil {
			return fmt.Errorf("could not clear %q: %w", key, err)
		}
	}
	shares, err := everyRow[personshare.Row](ctx, ex, personshare.New().
		Where(personshare.ToOrganizationID.Eq(organization), personshare.Fields.HasAnyKey(key)).
		ForNoKeyUpdate().
		Order(personshare.ID.Asc()))
	if err != nil {
		return fmt.Errorf("could not find who has %q: %w", key, err)
	}
	for _, share := range shares {
		current, err := participantFieldsOf(share.Fields)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(personfields.Merge(current, map[string]string{key: ""}))
		if err != nil {
			return fmt.Errorf("could not encode the participant's fields: %w", err)
		}
		mut := personshare.Mutate(share)
		mut.SetFields(encoded)
		if err := mut.Update(ctx, ex); err != nil {
			return fmt.Errorf("could not clear %q: %w", key, err)
		}
	}
	if err := personfield.Delete(ctx, ex, row.ID); err != nil {
		if errors.Is(err, runtime.ErrNoRow) {
			return fmt.Errorf("%w: this organization has no person field %q", apierr.ErrNotFound, key)
		}
		return fmt.Errorf("could not delete the person field %q: %w", key, err)
	}
	return nil
}

func personFieldFrom(row personfield.Row) (entities.PersonField, error) {
	field := entities.PersonField{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		Key:            row.Key,
		Label:          row.Label,
		Kind:           row.Kind,
		Position:       int(row.Position),
	}
	if project, ok := row.ProjectID.Get(); ok {
		field.Project = &entities.Project{ID: project}
	}
	if len(row.Options) > 0 {
		if err := json.Unmarshal(row.Options, &field.Options); err != nil {
			return entities.PersonField{}, fmt.Errorf("could not decode the options of %q: %w", row.Key, err)
		}
	}
	if len(row.Visibility) > 0 {
		if err := json.Unmarshal(row.Visibility, &field.Visibility); err != nil {
			return entities.PersonField{}, fmt.Errorf("could not decode who may read %q: %w", row.Key, err)
		}
	}
	return field, nil
}

// nonNil is an empty list for none, so the column holds [] rather than null.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
