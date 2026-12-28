package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/unitshare"
)

type unitShareRepository struct {
	conn
}

// NewUnitShareRepository keeps the units one organization shares with
// another.
func NewUnitShareRepository(c *db.Conn) contracts.UnitShareRepository {
	return &unitShareRepository{conn: conn{conn: c}}
}

// Share shares one of the organization's own units with another
// organization. Nobody is shared until that organization accepts.
func (r *unitShareRepository) Share(ctx context.Context, from, unitID, to uuid.UUID, by string) (entities.UnitShare, error) {
	if err := r.requireOwnOrganization(ctx, from); err != nil {
		return entities.UnitShare{}, err
	}
	if from == to {
		return entities.UnitShare{}, apierr.Invalidf("a unit is shared with another organization, not its own")
	}
	var out entities.UnitShare
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		unit, err := groupOf(txCtx, ex, from, unitID)
		if err != nil {
			return err
		}
		if _, found, err := organization.New().Where(organization.ID.Eq(to)).One(txCtx, ex); err != nil {
			return fmt.Errorf("could not read the organization to share with: %w", err)
		} else if !found {
			return fmt.Errorf("%w: no organization to share with", apierr.ErrNotFound)
		}
		ins := unitshare.Create()
		ins.SetWorkflowGroupID(unit.ID)
		ins.SetFromOrganizationID(from)
		ins.SetToOrganizationID(to)
		ins.SetSharedBy(by)
		ins.DoNothing()
		row, err := ins.Insert(txCtx, ex)
		if errors.Is(err, runtime.ErrConflict) {
			return apierr.Invalidf("the unit %s is already shared with that organization", unit.Name)
		}
		if err != nil {
			return fmt.Errorf("could not share the unit %s: %w", unit.Name, err)
		}
		shares, err := unitSharesFrom(txCtx, ex, []unitshare.Row{row})
		if err != nil {
			return err
		}
		out = shares[0]
		return nil
	})
	return out, err
}

// List returns the units the organization shares with others and the units
// others share with it, accepted or not.
func (r *unitShareRepository) List(ctx context.Context, organizationID uuid.UUID) (entities.UnitShares, error) {
	out := entities.UnitShares{Outgoing: []entities.UnitShare{}, Incoming: []entities.UnitShare{}}
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return out, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return out, err
	}
	rows, err := everyRow[unitshare.Row](ctx, ex, unitshare.New().AnyOf(
		unitshare.And(unitshare.FromOrganizationID.Eq(organizationID)),
		unitshare.And(unitshare.ToOrganizationID.Eq(organizationID)),
	))
	if err != nil {
		return out, fmt.Errorf("could not read the organization's unit shares: %w", err)
	}
	shares, err := unitSharesFrom(ctx, ex, rows)
	if err != nil {
		return out, err
	}
	for _, share := range shares {
		if share.From.ID == organizationID {
			out.Outgoing = append(out.Outgoing, share)
		} else {
			out.Incoming = append(out.Incoming, share)
		}
	}
	return out, nil
}

// Accept takes a unit share made with the organization and shares
// everybody in the unit now. Somebody whose username the organization
// already uses is left out and named, rather than refusing the whole unit.
// Accepting one already accepted changes nothing.
func (r *unitShareRepository) Accept(ctx context.Context, organizationID, shareID uuid.UUID, by string) (entities.UnitShare, error) {
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.UnitShare{}, err
	}
	var out entities.UnitShare
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		row, err := unitShareOf(txCtx, ex, shareID, unitshare.ToOrganizationID.Eq(organizationID))
		if err != nil {
			return err
		}
		if !row.AcceptedAt.Valid {
			var m unitshare.Mut
			m.SetAcceptedBy(by)
			m.SetAcceptedAtNow()
			m.SetUpdatedAtNow()
			if _, err := unitshare.New().Where(unitshare.ID.Eq(row.ID)).UpdateAll(txCtx, ex, m); err != nil {
				return fmt.Errorf("could not accept the unit share: %w", err)
			}
			if err := syncEveryUnitShare(txCtx, ex, row.FromOrganizationID); err != nil {
				return err
			}
		}
		if row, err = unitShareOf(txCtx, ex, shareID); err != nil {
			return err
		}
		shares, err := unitSharesFrom(txCtx, ex, []unitshare.Row{row})
		if err != nil {
			return err
		}
		out = shares[0]
		return nil
	})
	return out, err
}

// End ends a unit share from either side. Everybody shared through it
// stops being shared, unless another unit share covers them, and what the
// receiving organization kept about them goes. With apply false it only
// says so.
func (r *unitShareRepository) End(ctx context.Context, organizationID, shareID uuid.UUID, apply bool) (entities.UnitShareEnding, error) {
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.UnitShareEnding{}, err
	}
	var out entities.UnitShareEnding
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		row, err := unitShareOf(txCtx, ex, shareID)
		if err != nil {
			return err
		}
		if row.FromOrganizationID != organizationID && row.ToOrganizationID != organizationID {
			return fmt.Errorf("%w: the organization has no such unit share", apierr.ErrNotFound)
		}
		shares, err := unitSharesFrom(txCtx, ex, []unitshare.Row{row})
		if err != nil {
			return err
		}
		out.Share = shares[0]
		if err := countEnding(txCtx, ex, row, &out); err != nil {
			return err
		}
		if !apply {
			return nil
		}
		if err := syncEveryUnitShare(txCtx, ex, row.FromOrganizationID, row.ID); err != nil {
			return err
		}
		if _, err := unitshare.New().Where(unitshare.ID.Eq(row.ID)).DeleteAll(txCtx, ex); err != nil {
			return fmt.Errorf("could not end the unit share: %w", err)
		}
		out.Applied = true
		return nil
	})
	return out, err
}

// unitShareOf reads one unit share, locked, narrowed by where.
func unitShareOf(ctx context.Context, ex runtime.Executor, shareID uuid.UUID, where ...unitshare.Pred) (unitshare.Row, error) {
	row, found, err := unitshare.New().
		Where(unitshare.ID.Eq(shareID)).
		Where(where...).
		ForUpdate().
		One(ctx, ex)
	if err != nil {
		return row, fmt.Errorf("could not read the unit share: %w", err)
	}
	if !found {
		return row, fmt.Errorf("%w: the organization has no such unit share", apierr.ErrNotFound)
	}
	return row, nil
}
