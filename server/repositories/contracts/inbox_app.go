package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// InboxAppRepository keeps the keys organizations give third-party apps, in
// the main database.
type InboxAppRepository interface {
	// Create records an app under the hash of its key.
	Create(ctx context.Context, app entities.InboxApp, tokenHash string) error
	// ListByOrganization returns an organization's apps, newest first,
	// revoked and expired ones included.
	ListByOrganization(ctx context.Context, organizationID uuid.UUID) ([]entities.InboxApp, error)
	// Get returns one of the organization's apps. apierr.ErrNotFound when it
	// has none with that id.
	Get(ctx context.Context, organizationID, id uuid.UUID) (entities.InboxApp, error)
	// Revoke stops one of the organization's apps. apierr.ErrNotFound when it
	// has no unrevoked app with that id.
	Revoke(ctx context.Context, organizationID, id uuid.UUID, at time.Time) error
	// GetByHash returns the unrevoked app a key is, expired or not.
	// apierr.ErrNotFound when there is none.
	GetByHash(ctx context.Context, tokenHash string) (entities.InboxApp, error)
	// FindPeople returns the ids of the live people of the organization whom
	// who names: by id, username or email, ignoring case for the last two.
	// projects are the organization's projects, for people kept by a project
	// before people belonged to the organization. At most two, which is
	// enough to tell one from many.
	FindPeople(ctx context.Context, organizationID uuid.UUID, projects []uuid.UUID, who string) ([]uuid.UUID, error)
	// MarkUsed records when an app was last used.
	MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error
}
