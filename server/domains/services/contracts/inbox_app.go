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

	// GetPersonalKeyPolicy says whether the organization's people may make
	// their own API keys, and for how long at most.
	GetPersonalKeyPolicy(ctx context.Context, organizationID uuid.UUID) (entities.PersonalKeyPolicy, error)
	// SetPersonalKeyPolicy turns people's own keys on or off and sets their
	// longest life. A shorter one reaches the keys already made.
	SetPersonalKeyPolicy(ctx context.Context, organizationID uuid.UUID, actor string, keysOn bool, maxDays int) (entities.PersonalKeyPolicy, error)
}
