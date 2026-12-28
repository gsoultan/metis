package entities

import (
	"time"

	"github.com/google/uuid"
)

// OrganizationRef names an organization.
type OrganizationRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// PersonShare lets another organization give work to somebody whose home is
// one organization. The home organization shares; the other organization
// accepts before the person appears there. Either side can end it.
type PersonShare struct {
	ID uuid.UUID `json:"id"`
	// Person is who is shared: only their name, username and email cross to
	// the other organization, never the home organization's groups or
	// fields for them.
	Person     PersonRef       `json:"person"`
	Email      string          `json:"email,omitzero"`
	From       OrganizationRef `json:"from"`
	To         OrganizationRef `json:"to"`
	SharedBy   string          `json:"shared_by"`
	SharedAt   time.Time       `json:"shared_at"`
	AcceptedBy string          `json:"accepted_by,omitzero"`
	// AcceptedAt is nil while the share waits for the other organization.
	AcceptedAt *time.Time `json:"accepted_at,omitzero"`
	// Unit is the unit the person is shared through, nil for a share of
	// the person alone. Such a share ends when they leave the unit, or with
	// the unit's share, and not on its own.
	Unit *UnitRef `json:"unit,omitzero"`
}

// Accepted reports whether the other organization took the share.
func (s PersonShare) Accepted() bool { return s.AcceptedAt != nil }

// PersonShares is an organization's shares: the people it shares with
// others, and the people others share with it.
type PersonShares struct {
	Outgoing []PersonShare `json:"outgoing"`
	Incoming []PersonShare `json:"incoming"`
}

// ShareEnding is what ending a share takes from the organization the person
// was shared with: its groups' memberships of them and its projects' lists.
// Their home organization keeps everything of its own.
type ShareEnding struct {
	Share PersonShare `json:"share"`
	// Groups counts the receiving organization's groups the person leaves.
	Groups int `json:"groups"`
	// Projects counts its projects whose list the person leaves.
	Projects int `json:"projects"`
	// Applied is false for a dry run.
	Applied bool `json:"applied"`
}
