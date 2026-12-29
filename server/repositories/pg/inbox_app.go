package pg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/inboxapp"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
	"github.com/rs/zerolog/log"
)

type inboxAppRepository struct {
	conn *db.Conn
}

// NewInboxAppRepository keeps organizations' inbox app keys in the main
// database.
//
// Not scoped by tenant: a key is presented by an app that is not signed in,
// so there is no tenant to scope it by. Every read is by the key's hash, or by
// the organization the administrator acts in, which every method takes.
func NewInboxAppRepository(conn *db.Conn) contracts.InboxAppRepository {
	return &inboxAppRepository{conn: conn}
}

func (r *inboxAppRepository) Create(ctx context.Context, app entities.InboxApp, tokenHash string) error {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	units, err := json.Marshal(nonNilUnits(app.Units))
	if err != nil {
		return fmt.Errorf("could not record the app's units: %w", err)
	}
	ins := inboxapp.Create()
	ins.SetID(app.ID)
	ins.SetOrganizationID(app.OrganizationID)
	ins.SetName(app.Name)
	ins.SetPrefix(app.Prefix)
	ins.SetTokenHash(tokenHash)
	ins.SetAllPeople(app.AllPeople)
	ins.SetUnits(units)
	ins.SetIncludeInside(app.IncludeInside)
	ins.SetCanClaim(app.CanClaim)
	ins.SetCanComplete(app.CanComplete)
	ins.SetCreatedBy(app.CreatedBy)
	if app.ExpiresAt != nil {
		ins.SetExpiresAt(app.ExpiresAt.UTC())
	}
	if _, err := ins.Insert(ctx, ex); err != nil {
		return fmt.Errorf("could not record the app: %w", err)
	}
	return nil
}

func (r *inboxAppRepository) ListByOrganization(ctx context.Context, organizationID uuid.UUID) ([]entities.InboxApp, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := everyRow[inboxapp.Row](ctx, ex, inboxapp.New().
		Where(inboxapp.OrganizationID.Eq(organizationID)).
		Order(inboxapp.CreatedAt.Desc(), inboxapp.ID.Desc()))
	if err != nil {
		return nil, fmt.Errorf("could not list the inbox apps: %w", err)
	}
	out := make([]entities.InboxApp, 0, len(rows))
	for _, row := range rows {
		out = append(out, inboxAppFrom(row))
	}
	return out, nil
}

func (r *inboxAppRepository) Get(ctx context.Context, organizationID, id uuid.UUID) (entities.InboxApp, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return entities.InboxApp{}, err
	}
	row, found, err := inboxapp.New().
		Where(inboxapp.ID.Eq(id), inboxapp.OrganizationID.Eq(organizationID)).
		One(ctx, ex)
	if err != nil {
		return entities.InboxApp{}, fmt.Errorf("could not read the inbox app: %w", err)
	}
	if !found {
		return entities.InboxApp{}, fmt.Errorf("%w: no such inbox app", apierr.ErrNotFound)
	}
	return inboxAppFrom(row), nil
}

func (r *inboxAppRepository) Revoke(ctx context.Context, organizationID, id uuid.UUID, at time.Time) error {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	row, found, err := inboxapp.New().
		Where(inboxapp.ID.Eq(id), inboxapp.OrganizationID.Eq(organizationID), inboxapp.RevokedAt.IsNull()).
		One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the inbox app: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: no such inbox app", apierr.ErrNotFound)
	}
	mut := inboxapp.Mutate(row)
	mut.SetRevokedAt(at.UTC())
	if err := mut.Update(ctx, ex); err != nil {
		return fmt.Errorf("could not revoke the inbox app: %w", err)
	}
	return nil
}

func (r *inboxAppRepository) GetByHash(ctx context.Context, tokenHash string) (entities.InboxApp, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return entities.InboxApp{}, err
	}
	row, found, err := inboxapp.New().
		Where(inboxapp.TokenHash.Eq(tokenHash), inboxapp.RevokedAt.IsNull()).
		One(ctx, ex)
	if err != nil {
		return entities.InboxApp{}, fmt.Errorf("could not read the inbox app: %w", err)
	}
	if !found {
		return entities.InboxApp{}, fmt.Errorf("%w: no such inbox app", apierr.ErrNotFound)
	}
	return inboxAppFrom(row), nil
}

func (r *inboxAppRepository) MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	// Only the one column, keyed by id: an app revoked at the same moment
	// stays revoked.
	mut := inboxapp.MutateKey(id)
	mut.SetLastUsedAt(at.UTC())
	if err := mut.Update(ctx, ex); err != nil && !errors.Is(err, runtime.ErrNoRow) {
		return fmt.Errorf("could not record the inbox app's use: %w", err)
	}
	return nil
}

func (r *inboxAppRepository) FindPeople(ctx context.Context, organizationID uuid.UUID, projects []uuid.UUID, who string) ([]uuid.UUID, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	named := []workflowuser.Grp{
		workflowuser.And(workflowuser.Username.EqLower(who)),
		workflowuser.And(workflowuser.Email.EqLower(who)),
	}
	if id, err := uuid.Parse(who); err == nil {
		named = append(named, workflowuser.And(workflowuser.ID.Eq(id)))
	}
	home := []workflowuser.Grp{workflowuser.And(workflowuser.OrganizationID.Eq(organizationID))}
	if len(projects) > 0 {
		home = append(home, workflowuser.And(workflowuser.OrganizationID.IsNull(), workflowuser.ProjectID.In(uuidBytes(projects)...)))
	}
	rows, err := workflowuser.New().AnyOf(named...).AnyOf(home...).Limit(2).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not look the person up: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

func uuidBytes(ids []uuid.UUID) [][16]byte {
	out := make([][16]byte, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

func nonNilUnits(units []string) []string {
	if units == nil {
		return []string{}
	}
	return units
}

func inboxAppFrom(row inboxapp.Row) entities.InboxApp {
	app := entities.InboxApp{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		Name:           row.Name,
		Prefix:         row.Prefix,
		AllPeople:      row.AllPeople,
		IncludeInside:  row.IncludeInside,
		CanClaim:       row.CanClaim,
		CanComplete:    row.CanComplete,
		CreatedBy:      row.CreatedBy,
		CreatedAt:      row.CreatedAt,
	}
	// A column this repository wrote; one that will not read is an empty
	// list, which limits the app to nobody rather than to everybody.
	if err := json.Unmarshal(row.Units, &app.Units); err != nil {
		app.Units = nil
		log.Warn().Err(err).Str("app_id", app.ID.String()).Msg("an inbox app's units could not be read; it acts for nobody until they are set again")
	}
	if at, ok := row.ExpiresAt.Get(); ok {
		app.ExpiresAt = &at
	}
	if at, ok := row.LastUsedAt.Get(); ok {
		app.LastUsedAt = &at
	}
	if at, ok := row.RevokedAt.Get(); ok {
		app.RevokedAt = &at
	}
	return app
}
