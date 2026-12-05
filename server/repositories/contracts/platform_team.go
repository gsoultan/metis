package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PlatformTeamRepository keeps the platform team: the owner and the super
// administrators. Installation-wide, in the main database, so no tenant scope
// applies.
type PlatformTeamRepository interface {
	// RoleOf is the account's place on the team, or "" when it has none.
	RoleOf(ctx context.Context, account uuid.UUID) (string, error)
	// Member is the account's row, with whether it has one.
	Member(ctx context.Context, account uuid.UUID) (entities.PlatformTeamMember, bool, error)
	// List is the whole team, the owner first.
	List(ctx context.Context) ([]entities.PlatformTeamMember, error)

	// AddSuperAdmin puts a live account on the team. An account already on
	// it is refused with apierr.ErrInvalidArgument, and one that does not
	// exist with apierr.ErrNotFound.
	AddSuperAdmin(ctx context.Context, account uuid.UUID, grantedBy string) error
	// RemoveSuperAdmin takes a super administrator off the team. The owner is
	// not one, and is refused with apierr.ErrNotFound like anybody else who
	// is not.
	RemoveSuperAdmin(ctx context.Context, account uuid.UUID) error

	// OfferOwnership withdraws any offer standing and offers the ownership to
	// one super administrator, refused with apierr.ErrNotFound when the
	// account is not one.
	OfferOwnership(ctx context.Context, to uuid.UUID, at time.Time) error
	// WithdrawOwnershipOffers withdraws every offer standing.
	WithdrawOwnershipOffers(ctx context.Context) error
	// TakeOwnership makes the account the owner and the owner a super
	// administrator, in one statement each, inside the caller's transaction.
	// Only an account holding an offer can take it: apierr.ErrNotFound
	// otherwise.
	TakeOwnership(ctx context.Context, account uuid.UUID) error

	// EnsureOwner gives the installation an owner when it has none, and says
	// who the owner is. When the operator names accounts, the first of them
	// that exists is chosen; only when they name nobody is the longest-serving
	// super administrator chosen, and then the oldest account holding the
	// administrator role in every organization — which, on an installation
	// that never had a team, is the account that set it up. uuid.Nil when
	// nobody qualifies yet.
	EnsureOwner(ctx context.Context, named []uuid.UUID) (uuid.UUID, error)
}
