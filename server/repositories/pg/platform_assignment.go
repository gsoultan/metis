package pg

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/platformassignment"
	"github.com/gsoultan/metis/server/repositories/store/user"
)

type platformAssignmentRepository struct{ conn }

// NewPlatformAssignmentRepository returns the platform team's assignments to
// organizations. Installation-wide, so no tenant scope applies.
func NewPlatformAssignmentRepository(c *db.Conn) contracts.PlatformAssignmentRepository {
	return &platformAssignmentRepository{conn{conn: c}}
}

// maxOpenAssignments bounds one account's open assignments: an account holds
// one per organization, and every request it makes reads them.
const maxOpenAssignments = 1000

func (r *platformAssignmentRepository) Open(ctx context.Context, account uuid.UUID, at time.Time) ([]entities.PlatformAssignment, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := platformassignment.New().
		Where(platformassignment.UserID.Eq(account), platformassignment.EndedAt.IsNull(),
			platformassignment.ExpiresAt.Gt(at.UTC())).
		Order(platformassignment.CreatedAt.Asc(), platformassignment.ID.Asc()).
		Limit(maxOpenAssignments).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the account's assignments: %w", err)
	}
	out := make([]entities.PlatformAssignment, 0, len(rows))
	for _, row := range rows {
		out = append(out, platformAssignmentOf(row))
	}
	return out, nil
}

func (r *platformAssignmentRepository) Assign(ctx context.Context, a entities.PlatformAssignment) (entities.PlatformAssignment, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return entities.PlatformAssignment{}, err
	}
	org, found, err := organization.New().Where(organization.ID.Eq(a.OrganizationID)).One(ctx, ex)
	if err != nil {
		return entities.PlatformAssignment{}, fmt.Errorf("could not read the organization: %w", err)
	}
	if !found {
		return entities.PlatformAssignment{}, fmt.Errorf("%w: no such organization", apierr.ErrNotFound)
	}
	if _, err := r.endOpen(ctx, a.AccountID, a.OrganizationID, a.AssignedAt); err != nil {
		return entities.PlatformAssignment{}, err
	}
	a.ID = uuid.Must(uuid.NewV7())
	ins := platformassignment.Create()
	ins.SetID(a.ID)
	ins.SetCreatedAt(a.AssignedAt.UTC())
	ins.SetUpdatedAt(a.AssignedAt.UTC())
	ins.SetUserID(a.AccountID)
	ins.SetOrganizationID(a.OrganizationID)
	ins.SetRole(a.Role)
	ins.SetReason(a.Reason)
	ins.SetExpiresAt(a.ExpiresAt.UTC())
	if _, err := ins.Insert(ctx, ex); err != nil {
		return entities.PlatformAssignment{}, fmt.Errorf("could not record the assignment: %w", err)
	}
	a.OrganizationName = org.Name
	return a, nil
}

func (r *platformAssignmentRepository) End(ctx context.Context, account, organization uuid.UUID, at time.Time) error {
	n, err := r.endOpen(ctx, account, organization, at)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: you are not assigned to that organization", apierr.ErrNotFound)
	}
	return nil
}

func (r *platformAssignmentRepository) EndAll(ctx context.Context, account uuid.UUID, at time.Time) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	if _, err := platformassignment.New().
		Where(platformassignment.UserID.Eq(account), platformassignment.EndedAt.IsNull(),
			platformassignment.ExpiresAt.Gt(at.UTC())).
		UpdateAll(ctx, ex, ended(at)); err != nil {
		return fmt.Errorf("could not end the account's assignments: %w", err)
	}
	return nil
}

func (r *platformAssignmentRepository) ForOrganization(ctx context.Context, org uuid.UUID, limit int) ([]entities.PlatformAssignment, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := platformassignment.New().Where(platformassignment.OrganizationID.Eq(org)).
		Order(platformassignment.CreatedAt.Desc(), platformassignment.ID.Desc()).
		Limit(int64(limit)).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's assignments: %w", err)
	}
	ids := make([][16]byte, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	names := make(map[[16]byte]string, len(rows))
	if len(ids) > 0 {
		found, err := user.New().Where(user.ID.In(ids...)).Limit(int64(len(ids))).All(ctx, ex, nil)
		if err != nil {
			return nil, fmt.Errorf("could not read the assigned accounts: %w", err)
		}
		for _, a := range found {
			names[a.ID] = a.Username
		}
	}
	out := make([]entities.PlatformAssignment, 0, len(rows))
	for _, row := range rows {
		a := platformAssignmentOf(row)
		a.Username = names[row.UserID]
		out = append(out, a)
	}
	return out, nil
}

// endOpen ends the account's open assignment to the organization, if any,
// and says how many it ended.
func (r *platformAssignmentRepository) endOpen(ctx context.Context, account, org uuid.UUID, at time.Time) (int64, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return 0, err
	}
	n, err := platformassignment.New().
		Where(platformassignment.UserID.Eq(account), platformassignment.OrganizationID.Eq(org),
			platformassignment.EndedAt.IsNull(), platformassignment.ExpiresAt.Gt(at.UTC())).
		UpdateAll(ctx, ex, ended(at))
	if err != nil {
		return 0, fmt.Errorf("could not end the assignment: %w", err)
	}
	return n, nil
}

func ended(at time.Time) platformassignment.Mut {
	var m platformassignment.Mut
	m.SetEndedAt(at.UTC())
	m.SetUpdatedAt(at.UTC())
	return m
}

func platformAssignmentOf(row platformassignment.Row) entities.PlatformAssignment {
	a := entities.PlatformAssignment{
		ID:             uuid.UUID(row.ID),
		AccountID:      uuid.UUID(row.UserID),
		OrganizationID: uuid.UUID(row.OrganizationID),
		Role:           row.Role,
		Reason:         row.Reason,
		AssignedAt:     row.CreatedAt.UTC(),
		ExpiresAt:      row.ExpiresAt.UTC(),
	}
	if at, ok := row.EndedAt.Get(); ok {
		at = at.UTC()
		a.EndedAt = &at
	}
	return a
}
