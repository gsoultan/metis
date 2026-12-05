package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// PlatformAssignmentRepository keeps the platform team's assignments to
// organizations. Installation-wide, in the main database, so no tenant scope
// applies. Rows are ended, never deleted: they are the organization's record
// of who was let in.
type PlatformAssignmentRepository interface {
	// Open is the account's assignments that let it in at the time, by
	// organization: one each.
	Open(ctx context.Context, account uuid.UUID, at time.Time) ([]entities.PlatformAssignment, error)
	// Assign ends the account's open assignment to the organization, if it
	// has one, and records the new one, in the caller's transaction. An
	// organization that does not exist is refused with apierr.ErrNotFound.
	Assign(ctx context.Context, a entities.PlatformAssignment) (entities.PlatformAssignment, error)
	// End ends the account's open assignment to the organization, refused
	// with apierr.ErrNotFound when it has none.
	End(ctx context.Context, account, organization uuid.UUID, at time.Time) error
	// EndAll ends every open assignment of the account, as it leaves the team.
	EndAll(ctx context.Context, account uuid.UUID, at time.Time) error
	// ForOrganization is the organization's assignments, open or not, newest
	// first, with the holders' usernames.
	ForOrganization(ctx context.Context, organization uuid.UUID, limit int) ([]entities.PlatformAssignment, error)
}
