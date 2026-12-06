package pg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/platformteammember"
	"github.com/gsoultan/metis/server/repositories/store/user"
)

type platformTeamRepository struct{ conn }

// NewPlatformTeamRepository returns the platform team. Installation-wide, so
// no tenant scope applies.
func NewPlatformTeamRepository(c *db.Conn) contracts.PlatformTeamRepository {
	return &platformTeamRepository{conn{conn: c}}
}

// maxPlatformTeam bounds the team read: a handful of people run an
// installation, and the page lists them all.
const maxPlatformTeam = 500

func (r *platformTeamRepository) RoleOf(ctx context.Context, account uuid.UUID) (string, error) {
	if account == uuid.Nil {
		return "", nil
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return "", err
	}
	row, found, err := platformteammember.New().Where(platformteammember.UserID.Eq(account)).One(ctx, ex)
	if err != nil {
		return "", fmt.Errorf("could not read the platform team: %w", err)
	}
	if !found {
		return "", nil
	}
	return row.Role, nil
}

func (r *platformTeamRepository) Member(ctx context.Context, account uuid.UUID) (entities.PlatformTeamMember, bool, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return entities.PlatformTeamMember{}, false, err
	}
	row, found, err := platformteammember.New().Where(platformteammember.UserID.Eq(account)).One(ctx, ex)
	if err != nil || !found {
		if err != nil {
			err = fmt.Errorf("could not read the platform team: %w", err)
		}
		return entities.PlatformTeamMember{}, false, err
	}
	return platformTeamMemberOf(row), true, nil
}

func (r *platformTeamRepository) List(ctx context.Context) ([]entities.PlatformTeamMember, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := platformteammember.New().
		Order(platformteammember.CreatedAt.Asc(), platformteammember.ID.Asc()).
		Limit(maxPlatformTeam).All(ctx, ex, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the platform team: %w", err)
	}
	ids := make([][16]byte, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	accounts := make(map[[16]byte]user.Row, len(rows))
	if len(ids) > 0 {
		found, err := user.New().Where(user.ID.In(ids...)).Limit(maxPlatformTeam).All(ctx, ex, nil)
		if err != nil {
			return nil, fmt.Errorf("could not read the platform team's accounts: %w", err)
		}
		for _, a := range found {
			accounts[a.ID] = a
		}
	}
	out := make([]entities.PlatformTeamMember, 0, len(rows))
	owner := -1
	for _, row := range rows {
		a, live := accounts[row.UserID]
		if !live {
			// A deleted account keeps its row until the account is removed
			// for good; it runs nothing while it cannot sign in.
			continue
		}
		member := platformTeamMemberOf(row)
		member.Username = a.Username
		member.DisplayName = a.DisplayName
		member.Email = a.Email
		if member.Role == entities.PlatformOwner {
			owner = len(out)
		}
		out = append(out, member)
	}
	if owner > 0 {
		out[0], out[owner] = out[owner], out[0]
	}
	return out, nil
}

func (r *platformTeamRepository) AddSuperAdmin(ctx context.Context, account uuid.UUID, grantedBy string) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	exists, err := user.New().Where(user.ID.Eq(account)).Exists(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the account: %w", err)
	}
	if !exists {
		return fmt.Errorf("%w: no account with that id", apierr.ErrNotFound)
	}
	ins := platformteammember.Create()
	ins.SetID(uuid.Must(uuid.NewV7()))
	ins.SetUserID(account)
	ins.SetRole(entities.PlatformSuperAdmin)
	ins.SetGrantedBy(grantedBy)
	ins.DoNothing()
	if _, err := ins.Insert(ctx, ex); err != nil {
		if errors.Is(err, runtime.ErrConflict) {
			return apierr.Invalidf("that account is already on the platform team")
		}
		return fmt.Errorf("could not add the super administrator: %w", err)
	}
	return nil
}

func (r *platformTeamRepository) RemoveSuperAdmin(ctx context.Context, account uuid.UUID) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	n, err := platformteammember.New().
		Where(platformteammember.UserID.Eq(account), platformteammember.Role.Eq(entities.PlatformSuperAdmin)).
		DeleteAll(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not remove the super administrator: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: that account is not a super administrator", apierr.ErrNotFound)
	}
	return nil
}

func (r *platformTeamRepository) OfferOwnership(ctx context.Context, to uuid.UUID, at time.Time) error {
	if err := r.WithdrawOwnershipOffers(ctx); err != nil {
		return err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	var offered platformteammember.Mut
	offered.SetOwnershipOfferedAt(at.UTC())
	offered.SetUpdatedAt(at.UTC())
	n, err := platformteammember.New().
		Where(platformteammember.UserID.Eq(to), platformteammember.Role.Eq(entities.PlatformSuperAdmin)).
		UpdateAll(ctx, ex, offered)
	if err != nil {
		return fmt.Errorf("could not offer the ownership: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: the ownership can be offered only to a super administrator", apierr.ErrNotFound)
	}
	return nil
}

func (r *platformTeamRepository) WithdrawOwnershipOffers(ctx context.Context) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	var withdrawn platformteammember.Mut
	withdrawn.SetOwnershipOfferedAtNull()
	withdrawn.SetUpdatedAtNow()
	if _, err := platformteammember.New().Where(platformteammember.OwnershipOfferedAt.IsNotNull()).
		UpdateAll(ctx, ex, withdrawn); err != nil {
		return fmt.Errorf("could not withdraw the offer of the ownership: %w", err)
	}
	return nil
}

func (r *platformTeamRepository) TakeOwnership(ctx context.Context, account uuid.UUID) error {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	_, offered, err := platformteammember.New().
		Where(platformteammember.UserID.Eq(account), platformteammember.Role.Eq(entities.PlatformSuperAdmin),
			platformteammember.OwnershipOfferedAt.IsNotNull()).
		ForUpdate().One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the offer of the ownership: %w", err)
	}
	if !offered {
		return fmt.Errorf("%w: no offer of the ownership is waiting for you", apierr.ErrNotFound)
	}
	// The owner steps down first: the database holds to one owner, so the
	// account taking over cannot become one while the other still is.
	var steppedDown platformteammember.Mut
	steppedDown.SetRole(entities.PlatformSuperAdmin)
	steppedDown.SetUpdatedAtNow()
	if _, err := platformteammember.New().Where(platformteammember.Role.Eq(entities.PlatformOwner)).
		UpdateAll(ctx, ex, steppedDown); err != nil {
		return fmt.Errorf("could not hand over the ownership: %w", err)
	}
	var tookOver platformteammember.Mut
	tookOver.SetRole(entities.PlatformOwner)
	tookOver.SetOwnershipOfferedAtNull()
	tookOver.SetUpdatedAtNow()
	if _, err := platformteammember.New().Where(platformteammember.UserID.Eq(account)).
		UpdateAll(ctx, ex, tookOver); err != nil {
		return fmt.Errorf("could not hand over the ownership: %w", err)
	}
	return nil
}

func (r *platformTeamRepository) EnsureOwner(ctx context.Context, named []uuid.UUID) (uuid.UUID, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if owner, found, err := r.owner(ctx, ex); err != nil || found {
		return owner, err
	}
	chosen, err := r.ownerCandidate(ctx, ex, named)
	if err != nil || chosen == uuid.Nil {
		return uuid.Nil, err
	}
	if err := r.makeOwner(ctx, ex, chosen); err != nil {
		return uuid.Nil, err
	}
	// Read back rather than assumed: another server starting at the same
	// moment may have chosen first, and its choice stands.
	owner, _, err := r.owner(ctx, ex)
	return owner, err
}

func (r *platformTeamRepository) owner(ctx context.Context, ex runtime.Executor) (uuid.UUID, bool, error) {
	row, found, err := platformteammember.New().Where(platformteammember.Role.Eq(entities.PlatformOwner)).One(ctx, ex)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("could not read the platform owner: %w", err)
	}
	return uuid.UUID(row.UserID), found, nil
}

// ownerCandidate is who becomes the owner of an installation that has none.
// The operator's list, when it names anybody, decides alone: falling back to
// another account while the named one is not created yet would hand the
// installation to somebody the operator did not choose.
func (r *platformTeamRepository) ownerCandidate(ctx context.Context, ex runtime.Executor, named []uuid.UUID) (uuid.UUID, error) {
	if len(named) > 0 {
		for _, id := range named {
			exists, err := user.New().Where(user.ID.Eq(id)).Exists(ctx, ex)
			if err != nil {
				return uuid.Nil, fmt.Errorf("could not read the account the operator names: %w", err)
			}
			if exists {
				return id, nil
			}
		}
		return uuid.Nil, nil
	}
	senior, found, err := platformteammember.New().Where(platformteammember.Role.Eq(entities.PlatformSuperAdmin)).
		Order(platformteammember.CreatedAt.Asc(), platformteammember.ID.Asc()).One(ctx, ex)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not read the platform team: %w", err)
	}
	if found {
		return uuid.UUID(senior.UserID), nil
	}
	first, found, err := user.New().Where(user.Roles.HasAnyKey(adminSpellings...)).
		Order(user.CreatedAt.Asc(), user.ID.Asc()).One(ctx, ex)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not look for the account that set the installation up: %w", err)
	}
	if !found {
		return uuid.Nil, nil
	}
	return uuid.UUID(first.ID), nil
}

func (r *platformTeamRepository) makeOwner(ctx context.Context, ex runtime.Executor, account uuid.UUID) error {
	var promoted platformteammember.Mut
	promoted.SetRole(entities.PlatformOwner)
	promoted.SetOwnershipOfferedAtNull()
	promoted.SetUpdatedAtNow()
	n, err := platformteammember.New().Where(platformteammember.UserID.Eq(account)).UpdateAll(ctx, ex, promoted)
	if err != nil {
		if errors.Is(err, runtime.ErrUniqueViolation) {
			return nil
		}
		return fmt.Errorf("could not make the platform owner: %w", err)
	}
	if n > 0 {
		return nil
	}
	ins := platformteammember.Create()
	ins.SetID(uuid.Must(uuid.NewV7()))
	ins.SetUserID(account)
	ins.SetRole(entities.PlatformOwner)
	ins.SetGrantedBy("")
	ins.DoNothing()
	if _, err := ins.Insert(ctx, ex); err != nil && !errors.Is(err, runtime.ErrConflict) {
		return fmt.Errorf("could not make the platform owner: %w", err)
	}
	return nil
}

func platformTeamMemberOf(row platformteammember.Row) entities.PlatformTeamMember {
	member := entities.PlatformTeamMember{
		AccountID: uuid.UUID(row.UserID),
		Role:      row.Role,
		GrantedBy: row.GrantedBy,
		AddedAt:   row.CreatedAt.UTC(),
	}
	if at, ok := row.OwnershipOfferedAt.Get(); ok {
		at = at.UTC()
		member.OwnershipOfferedAt = &at
	}
	return member
}
