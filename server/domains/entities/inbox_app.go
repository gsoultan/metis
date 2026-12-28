package entities

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// InboxApp is a key an organization gave one third-party app, as its
// administrators see it: never the key itself, which is shown once, when it
// is made.
//
// The app acts for one person per call, named in the Metis-Act-As header, and
// only on that person's inbox: listing, opening, and, when allowed, claiming,
// releasing and completing their tasks, exactly as that person could after
// signing in.
type InboxApp struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	Prefix         string    `json:"prefix"`
	// AllPeople lets it act for anybody active in the organization;
	// otherwise only for people in Units, and the units inside them when
	// IncludeInside is set.
	AllPeople     bool     `json:"all_people"`
	Units         []string `json:"units,omitzero"`
	IncludeInside bool     `json:"include_inside"`
	CanClaim      bool     `json:"can_claim"`
	CanComplete   bool     `json:"can_complete"`

	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitzero"`
	LastUsedAt *time.Time `json:"last_used_at,omitzero"`
	RevokedAt  *time.Time `json:"revoked_at,omitzero"`
}

// Live reports whether the key still works at now.
func (a InboxApp) Live(now time.Time) bool {
	return a.RevokedAt == nil && (a.ExpiresAt == nil || now.Before(*a.ExpiresAt))
}

// ActingApp is the inbox app a request came through, carried on the Person it
// acts for.
type ActingApp struct {
	ID          uuid.UUID
	Name        string
	CanClaim    bool
	CanComplete bool
}

type viaKey struct{}

// Via is what a person's request came through other than their own sign-in:
// an inbox app, or one of their API keys.
type Via struct {
	// Label says it in words, such as "inbox app HR portal".
	Label string
	// ID is the app's or key's id, so the log can be read by app.
	ID uuid.UUID
}

// WithVia records on ctx what a person's request came through. The audit
// trail writes it beside the person, so a row says both who and through what.
func WithVia(ctx context.Context, via Via) context.Context {
	if via.Label == "" {
		return ctx
	}
	return context.WithValue(ctx, viaKey{}, via)
}

// ViaFrom is what WithVia recorded, and whether anything was.
func ViaFrom(ctx context.Context) (Via, bool) {
	via, ok := ctx.Value(viaKey{}).(Via)
	return via, ok
}

type actAsKey struct{}

// WithActAs carries the person an inbox app named for a request, as the
// request said it, to where its key is checked.
func WithActAs(ctx context.Context, who string) context.Context {
	return context.WithValue(ctx, actAsKey{}, who)
}

// ActAsFrom is what WithActAs carried, or "".
func ActAsFrom(ctx context.Context) string {
	if who, ok := ctx.Value(actAsKey{}).(string); ok {
		return who
	}
	return ""
}
