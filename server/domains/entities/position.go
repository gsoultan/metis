package entities

import (
	"time"

	"github.com/google/uuid"
)

// MaxPositionTitleLength bounds a position's title, the width of its column.
const MaxPositionTitleLength = 120

// Position is what a person is in one unit: whether they lead it, whether it
// is their main one, what they are called there and who they report to
// there. A person may hold several, one per unit.
//
// It is the shape a position is written in. PersonPosition is the shape it
// is read in.
type Position struct {
	// Role is GroupRoleMember or GroupRoleHead. Empty means a member.
	Role string `json:"role"`
	// Main makes this the person's main position in the organization: the
	// one "the starter's unit" and "the starter's manager" read.
	Main bool `json:"main"`
	// Title is what they are called in it, such as Payables Lead.
	Title string `json:"title,omitzero"`
	// ReportsTo is the person they report to in it, or nil for nobody.
	ReportsTo *uuid.UUID `json:"reports_to_id,omitzero"`
	// ValidFrom and ValidUntil bound an acting or temporary position. Outside
	// them it is kept but not held.
	ValidFrom  *time.Time `json:"valid_from,omitzero"`
	ValidUntil *time.Time `json:"valid_until,omitzero"`
	// FromDirectory says a directory sync placed the person here. Set only
	// by a sync; a position set by hand is never from the directory.
	FromDirectory bool `json:"-"`
}

// HeldAt says whether a position with these dates is held at t: from
// ValidFrom (inclusive) to ValidUntil (exclusive). No dates is always held.
func HeldAt(t time.Time, from, until *time.Time) bool {
	if from != nil && t.Before(*from) {
		return false
	}
	return until == nil || t.Before(*until)
}

// PersonPosition is one of a person's positions as People reads it.
type PersonPosition struct {
	GroupID   uuid.UUID `json:"group_id"`
	GroupName string    `json:"group_name"`
	Head      bool      `json:"head"`
	Main      bool      `json:"main"`
	Title     string    `json:"title,omitzero"`
	// ReportsTo is who they report to in it, nil for nobody.
	ReportsTo  *PersonRef `json:"reports_to,omitzero"`
	ValidFrom  *time.Time `json:"valid_from,omitzero"`
	ValidUntil *time.Time `json:"valid_until,omitzero"`
	// Held says the position is held now, inside its dates.
	Held bool `json:"held"`
	// FromDirectory says a directory sync placed the person here: the next
	// sync moves or ends it, and an edit by hand makes it the person's own.
	FromDirectory bool `json:"from_directory,omitzero"`
}

// MainPosition is the position that answers "the person's unit": the one
// marked main among those held now, or the only one held. False when there
// is none, or several and none is marked.
func MainPosition(positions []PersonPosition) (PersonPosition, bool) {
	var held []PersonPosition
	for _, p := range positions {
		if !p.Held {
			continue
		}
		if p.Main {
			return p, true
		}
		held = append(held, p)
	}
	if len(held) == 1 {
		return held[0], true
	}
	return PersonPosition{}, false
}
