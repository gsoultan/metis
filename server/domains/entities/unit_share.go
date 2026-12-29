package entities

import (
	"time"

	"github.com/google/uuid"
)

// UnitRef names one of an organization's units.
type UnitRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// UnitShare lets another organization give work to everybody in one of an
// organization's units, the units inside it included. The home organization
// shares; the other organization accepts once, and from then on each person
// who joins the unit is shared and each who leaves stops being shared.
type UnitShare struct {
	ID         uuid.UUID       `json:"id"`
	Unit       UnitRef         `json:"unit"`
	From       OrganizationRef `json:"from"`
	To         OrganizationRef `json:"to"`
	SharedBy   string          `json:"shared_by"`
	SharedAt   time.Time       `json:"shared_at"`
	AcceptedBy string          `json:"accepted_by,omitzero"`
	// AcceptedAt is nil while the share waits for the other organization.
	AcceptedAt *time.Time `json:"accepted_at,omitzero"`
	// People counts the home organization's people in the unit now.
	People int `json:"people"`
	// NotShared is who in the unit is not shared through it, and why: the
	// other organization already has somebody of their username.
	NotShared []UnitShareGap `json:"not_shared,omitzero"`
}

// Accepted reports whether the other organization took the share.
func (s UnitShare) Accepted() bool { return s.AcceptedAt != nil }

// UnitShareGap is somebody in a shared unit the share does not reach.
type UnitShareGap struct {
	Person PersonRef `json:"person"`
	Reason string    `json:"reason"`
}

// UnitShares is an organization's unit shares: the units it shares with
// others, and the units others share with it.
type UnitShares struct {
	Outgoing []UnitShare `json:"outgoing"`
	Incoming []UnitShare `json:"incoming"`
}

// UnitShareEnding is what ending a unit share takes from the organization
// it was made with: the people shared through it, and their places in its
// units and on its projects' lists.
type UnitShareEnding struct {
	Share UnitShare `json:"share"`
	// People counts who stops being shared.
	People int `json:"people"`
	// Groups counts the receiving organization's unit memberships that go.
	Groups int `json:"groups"`
	// Projects counts the places on its projects' lists that go.
	Projects int `json:"projects"`
	// Applied is false for a dry run.
	Applied bool `json:"applied"`
}
