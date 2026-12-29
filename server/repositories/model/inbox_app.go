package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// InboxApp is a key an organization gives one third-party app, such as an HR
// portal or a chat bot, to show people their Metis tasks and let them act.
//
// One key acts for many people: every call names the person it acts for, and
// the engine checks that person as if they had signed in. The key reaches the
// People inbox routes and nothing else. Only the key's SHA-256 is kept, as for
// a person's own key; Prefix is kept so a list can say which key is which.
type InboxApp struct {
	storm.Model

	Organization Organization

	Name      string
	Prefix    string
	TokenHash string

	// AllPeople lets the app act for anybody active in the organization.
	// Otherwise only for people in Units (group names), and in the units
	// inside them when IncludeInside is set.
	AllPeople     bool
	Units         storm.JSON
	IncludeInside bool

	// CanClaim lets it claim and release tasks; CanComplete lets it complete
	// them. Reading the person's inbox is always allowed.
	CanClaim    bool
	CanComplete bool

	CreatedBy  string
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

func (a *InboxApp) Schema(t *storm.Table) {
	t.Name("inbox_apps")
	t.Col(&a.Name).Size(100)
	t.Col(&a.Prefix).Size(16)
	t.Col(&a.TokenHash).Size(64)
	t.Col(&a.CreatedBy).Size(255)
	t.Col(&a.Units).ConvertFrom(storm.JSONText).FillNulls(jsonNull)
	// A key is found by its hash on every request it makes.
	t.Index(&a.TokenHash).Unique().Named("ux_inbox_apps_token_hash")
}
