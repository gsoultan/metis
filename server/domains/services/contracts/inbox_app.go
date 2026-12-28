package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// InboxAppDraft is what an administrator says about a new inbox app.
type InboxAppDraft struct {
	Name          string
	AllPeople     bool
	Units         []string
	IncludeInside bool
	CanClaim      bool
	CanComplete   bool
	// ExpiresAt is when the key stops working; nil for never.
	ExpiresAt *time.Time
}

// InboxAppService lets an organization's administrators make, list, rotate
// and revoke the keys third-party apps act on people's inboxes with.
type InboxAppService interface {
	// CreateInboxApp makes an app's key and returns it with the key itself,
	// shown this once and never again.
	CreateInboxApp(ctx context.Context, organizationID uuid.UUID, actor string, draft InboxAppDraft) (entities.InboxApp, string, error)
	ListInboxApps(ctx context.Context, organizationID uuid.UUID) ([]entities.InboxApp, error)
	// RotateInboxApp makes a second key for an app, with the same settings
	// and a new expiry, leaving the old one working until it is revoked.
	RotateInboxApp(ctx context.Context, organizationID, id uuid.UUID, actor string, expiresAt *time.Time) (entities.InboxApp, string, error)
	RevokeInboxApp(ctx context.Context, organizationID, id uuid.UUID) error
}
