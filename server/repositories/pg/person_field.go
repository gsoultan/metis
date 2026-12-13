package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/personfield"
	"github.com/gsoultan/storm/v2/runtime"
)

type personFieldRepository struct {
	conn *db.Conn
	// scope answers whether a project is the caller's, asked before every
	// read and write that names one.
	scope *conn
	// people clears a deleted field's values, in the same transaction.
	people *workflowUserRepository
}

// NewPersonFieldRepository returns the storm-backed store of the fields a
// project keeps about its people.
func NewPersonFieldRepository(c *db.Conn) contracts.PersonFieldRepository {
	return &personFieldRepository{conn: c, scope: &conn{conn: c}, people: &workflowUserRepository{conn: c, scope: &conn{conn: c}}}
}

func (r *personFieldRepository) ListByProject(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error) {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	// A project has at most a few dozen fields, well inside one read.
	rows, err := personfield.New().
		Where(personfield.ProjectID.Eq(projectID)).
		Order(personfield.Position.Asc(), personfield.Key.Asc()).
		All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not list the project's person fields: %w", err)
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

func (r *personFieldRepository) Save(ctx context.Context, field entities.PersonField) (entities.PersonField, error) {
	if field.Project == nil || field.Project.ID == uuid.Nil {
		return entities.PersonField{}, apierr.Invalidf("a person field belongs to a project")
	}
	if err := r.scope.requireProjectInTenant(ctx, field.Project.ID); err != nil {
		return entities.PersonField{}, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return entities.PersonField{}, err
	}
	options, err := json.Marshal(nonNil(field.Options))
	if err != nil {
		return entities.PersonField{}, fmt.Errorf("could not encode the options of %q: %w", field.Key, err)
	}
	organization, err := organizationOf(ctx, ex, field.Project.ID)
	if err != nil {
		return entities.PersonField{}, err
	}
	ins := personfield.Create()
	ins.SetProjectID(field.Project.ID)
	ins.SetOrganizationID(organization)
	ins.SetKey(field.Key)
	ins.SetLabel(field.Label)
	ins.SetKind(field.Kind)
	ins.SetOptions(options)
	ins.SetPosition(int64(field.Position))
	visibility, err := json.Marshal(field.Visibility)
	if err != nil {
		return entities.PersonField{}, fmt.Errorf("could not encode who may read %q: %w", field.Key, err)
	}
	ins.SetVisibility(visibility)
	ins.OnConflictProjectIDKey()
	row, err := ins.Insert(ctx, ex)
	if err != nil {
		return entities.PersonField{}, fmt.Errorf("could not save the person field %q: %w", field.Key, err)
	}
	return personFieldFrom(row)
}

// Delete removes a project's field and everybody's value for it, in one
// transaction: a field gone with values left behind would be values nobody
// can see or clear, and a value cleared with the field still there would be
// a person quietly no longer matching a rule.
func (r *personFieldRepository) Delete(ctx context.Context, projectID uuid.UUID, key string) error {
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		row, found, err := personfield.New().
			Where(personfield.ProjectID.Eq(projectID), personfield.Key.Eq(key)).
			One(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not read the person field %q: %w", key, err)
		}
		if !found {
			return fmt.Errorf("%w: this project has no person field %q", apierr.ErrNotFound, key)
		}
		if err := r.people.ClearField(txCtx, projectID, key); err != nil {
			return err
		}
		if err := personfield.Delete(txCtx, ex, row.ID); err != nil {
			if errors.Is(err, runtime.ErrNoRow) {
				return fmt.Errorf("%w: this project has no person field %q", apierr.ErrNotFound, key)
			}
			return fmt.Errorf("could not delete the person field %q: %w", key, err)
		}
		return nil
	})
}

func personFieldFrom(row personfield.Row) (entities.PersonField, error) {
	field := entities.PersonField{
		ID:       row.ID,
		Project:  &entities.Project{ID: row.ProjectID},
		Key:      row.Key,
		Label:    row.Label,
		Kind:     row.Kind,
		Position: int(row.Position),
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
