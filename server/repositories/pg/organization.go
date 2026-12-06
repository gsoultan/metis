package pg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/storm/v2/runtime"
)

type organizationRepository struct{ conn }

// NewOrganizationRepository returns the store of tenants.
func NewOrganizationRepository(c *db.Conn) contracts.OrganizationRepository {
	return &organizationRepository{conn{conn: c}}
}

// Get returns one organization, if it is the caller's.
func (r *organizationRepository) Get(ctx context.Context, id uuid.UUID) (models.OrganizationModel, error) {
	if err := r.requireOwnOrganization(ctx, id); err != nil {
		return models.OrganizationModel{}, err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return models.OrganizationModel{}, err
	}
	row, found, err := organization.New().Where(organization.ID.Eq(id)).One(ctx, ex)
	if err != nil {
		return models.OrganizationModel{}, fmt.Errorf("could not read the organization: %w", err)
	}
	if !found {
		return models.OrganizationModel{}, fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
	}
	return organizationFrom(row), nil
}

// List returns the caller's organization, or every one for system work.
//
// A tenant sees one row, which is the one it is. Returning a list of one rather
// than the row itself is the contract the setup wizard and the organization
// picker already read, and narrowing it here would make the picker's "which
// tenant am I in" question unanswerable.
//
// System work sees every organization, not the store's first thousand; the id
// breaks ties in name so the keyset cursor is a position.
func (r *organizationRepository) List(ctx context.Context) ([]models.OrganizationModel, error) {
	scope, err := r.scopeOf(ctx)
	if err != nil {
		return nil, err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}

	q := organization.New().Order(organization.Name.Asc(), organization.ID.Asc())
	if !scope.unrestricted() {
		if scope.organization == uuid.Nil {
			return nil, nil
		}
		q = q.Where(organization.ID.Eq(scope.organization))
	}
	rows, err := everyRow[organization.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not list organizations: %w", err)
	}
	out := make([]models.OrganizationModel, 0, len(rows))
	for _, row := range rows {
		out = append(out, organizationFrom(row))
	}
	return out, nil
}

// ListByIDs returns the organizations with these ids, by name.
//
// Not narrowed to the tenant, and that is the point: it answers "which
// organizations may I switch to", which the one being worked in cannot. Pass
// only the memberships of the verified principal — the list the tenant
// resolver itself trusts — never ids from a request.
func (r *organizationRepository) ListByIDs(ctx context.Context, ids []uuid.UUID) ([]models.OrganizationModel, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([][16]byte, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id)
	}
	q := organization.New().
		Where(organization.ID.In(keys...)).
		Order(organization.Name.Asc(), organization.ID.Asc())
	rows, err := everyRow[organization.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not list the organizations: %w", err)
	}
	out := make([]models.OrganizationModel, 0, len(rows))
	for _, row := range rows {
		out = append(out, organizationFrom(row))
	}
	return out, nil
}

// Create adds an organization.
//
// Deliberately unscoped: creating a tenant is how a tenant comes to exist, so
// there is nothing to check it against. The setup wizard and the admin-gated
// endpoint are what decide who may do it.
func (r *organizationRepository) Create(ctx context.Context, o models.OrganizationModel) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	ins := organization.Create()
	if id := uuid.UUID(o.ID); id != uuid.Nil {
		ins.SetID(id)
	}
	ins.SetName(o.Name)
	setOrNullString(ins.SetDescription, ins.SetDescriptionNull, o.Description)
	if _, err := ins.Insert(ctx, ex); err != nil {
		if errors.Is(err, runtime.ErrUniqueViolation) {
			return fmt.Errorf("%w: an organization called %q already exists", apierr.ErrInvalidArgument, o.Name)
		}
		return fmt.Errorf("could not create the organization: %w", err)
	}
	return nil
}

func (r *organizationRepository) Update(ctx context.Context, o models.OrganizationModel) error {
	id := uuid.UUID(o.ID)
	if err := r.requireOwnOrganization(ctx, id); err != nil {
		return err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	row, found, err := organization.New().Where(organization.ID.Eq(id)).One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the organization: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
	}
	mut := organization.Mutate(row)
	mut.SetName(o.Name)
	setOrNullString(mut.SetDescription, mut.SetDescriptionNull, o.Description)
	if err := mut.Update(ctx, ex); err != nil {
		return fmt.Errorf("could not update the organization: %w", err)
	}
	return nil
}

// Delete removes an organization. Its projects go with it, by the cascade the
// model declares — leaving them would be rows scoped to a tenant that no longer
// exists, which nothing could ever read or remove.
func (r *organizationRepository) Delete(ctx context.Context, id uuid.UUID) error {
	if err := r.requireOwnOrganization(ctx, id); err != nil {
		return err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	if err := organization.Delete(ctx, ex, id); err != nil {
		if errors.Is(err, runtime.ErrNoRow) {
			return fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
		}
		return fmt.Errorf("could not delete the organization: %w", err)
	}
	return nil
}

// Count is how many organizations the installation holds.
//
// Deliberately unscoped, like Create: the number of tenants is not any one
// tenant's data, and the question it answers — whether the installation is
// shared — has the same answer whoever asks.
func (r *organizationRepository) Count(ctx context.Context) (int64, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return 0, err
	}
	n, err := organization.New().Count(ctx, ex)
	if err != nil {
		return 0, fmt.Errorf("could not count the organizations: %w", err)
	}
	return n, nil
}

func organizationFrom(row organization.Row) models.OrganizationModel {
	return models.OrganizationModel{
		Base: models.Base{
			ID:        models.UUID(row.ID),
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		},
		Name:        row.Name,
		Description: valueOr(row.Description),
	}
}

// maxPlatformOrganizations bounds the platform's list of organizations. The
// page lists them all and filters in the browser; an installation past this
// is one the list would page, which it does not yet.
const maxPlatformOrganizations = 10_000

func (r *organizationRepository) ListForPlatform(ctx context.Context) ([]entities.PlatformOrganization, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := organization.New().Order(organization.Name.Asc(), organization.ID.Asc()).
		Limit(maxPlatformOrganizations).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not list the organizations: %w", err)
	}
	out := make([]entities.PlatformOrganization, 0, len(rows))
	for _, row := range rows {
		o := entities.PlatformOrganization{
			ID:               uuid.UUID(row.ID),
			Name:             row.Name,
			Description:      valueOr(row.Description),
			CreatedAt:        row.CreatedAt.UTC(),
			SuspendedBy:      row.SuspendedBy,
			SuspensionReason: row.SuspensionReason,
		}
		if at, ok := row.SuspendedAt.Get(); ok {
			at = at.UTC()
			o.SuspendedAt = &at
		}
		out = append(out, o)
	}
	return out, nil
}

func (r *organizationRepository) Suspend(ctx context.Context, id uuid.UUID, by, reason string, at time.Time) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	var suspend organization.Mut
	suspend.SetSuspendedAt(at.UTC())
	suspend.SetSuspendedBy(by)
	suspend.SetSuspensionReason(reason)
	suspend.SetUpdatedAt(at.UTC())
	n, err := organization.New().Where(organization.ID.Eq(id), organization.SuspendedAt.IsNull()).
		UpdateAll(ctx, ex, suspend)
	if err != nil {
		return fmt.Errorf("could not suspend the organization: %w", err)
	}
	if n == 0 {
		return r.whyNot(ctx, ex, id, "already suspended")
	}
	forgetSuspensions(r.conn.conn)
	return nil
}

func (r *organizationRepository) Reactivate(ctx context.Context, id uuid.UUID) (time.Time, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return time.Time{}, err
	}
	row, found, err := organization.New().Where(organization.ID.Eq(id)).ForUpdate().One(ctx, ex)
	if err != nil {
		return time.Time{}, fmt.Errorf("could not read the organization: %w", err)
	}
	if !found {
		return time.Time{}, fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
	}
	since, suspended := row.SuspendedAt.Get()
	if !suspended {
		return time.Time{}, apierr.Invalidf("that organization is not suspended")
	}
	var reactivate organization.Mut
	reactivate.SetSuspendedAtNull()
	reactivate.SetSuspendedBy("")
	reactivate.SetSuspensionReason("")
	reactivate.SetUpdatedAtNow()
	if _, err := organization.New().Where(organization.ID.Eq(id)).UpdateAll(ctx, ex, reactivate); err != nil {
		return time.Time{}, fmt.Errorf("could not reactivate the organization: %w", err)
	}
	forgetSuspensions(r.conn.conn)
	return since.UTC(), nil
}

func (r *organizationRepository) DeleteSuspended(ctx context.Context, id uuid.UUID, name string) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	// Held until the transaction ends, so a reactivation or a rename between
	// the checks and the delete waits for it instead of slipping past them.
	row, found, err := organization.New().Where(organization.ID.Eq(id)).ForUpdate().One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the organization: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
	}
	if _, suspended := row.SuspendedAt.Get(); !suspended {
		return apierr.Invalidf("suspend the organization before deleting it")
	}
	if row.Name != name {
		return apierr.Invalidf("type the organization's name exactly as it is to delete it")
	}
	projects, err := project.New().Where(project.OrganizationID.Eq(id)).Count(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not count the organization's projects: %w", err)
	}
	if projects > 0 {
		return apierr.Invalidf("this organization still has %d project(s); its runs and history are kept "+
			"until they are removed, so remove them before deleting it", projects)
	}
	if err := organization.Delete(ctx, ex, id); err != nil {
		if errors.Is(err, runtime.ErrForeignKeyViolation) {
			return apierr.Invalidf("this organization still holds data that has to be removed before deleting it")
		}
		return fmt.Errorf("could not delete the organization: %w", err)
	}
	forgetSuspensions(r.conn.conn)
	return nil
}

func (r *organizationRepository) SuspendedIDs(ctx context.Context) ([]uuid.UUID, error) {
	held, err := suspendedScope(ctx, r.conn.conn)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(held.organizations))
	for _, id := range held.organizations {
		out = append(out, uuid.UUID(id))
	}
	return out, nil
}

// whyNot says why a change matched no row: no such organization, or the one
// state it could not be changed from.
func (r *organizationRepository) whyNot(ctx context.Context, ex runtime.Executor, id uuid.UUID, state string) error {
	exists, err := organization.New().Where(organization.ID.Eq(id)).Exists(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the organization: %w", err)
	}
	if !exists {
		return fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
	}
	return apierr.Invalidf("that organization is %s", state)
}
