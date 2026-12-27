package entities

import (
	"strings"

	"github.com/google/uuid"
)

// The kinds of value a person field holds.
const (
	PersonFieldText   = "text"
	PersonFieldChoice = "choice"
	PersonFieldYesNo  = "yes_no"
	// PersonFieldPerson holds the username of another person in the project:
	// "Reports to".
	PersonFieldPerson = "person"
	// PersonFieldNumber holds a number, tested with above, below and
	// between.
	PersonFieldNumber = "number"
)

// The values a yes/no field holds.
const (
	PersonFieldYes = "yes"
	PersonFieldNo  = "no"
)

// PersonField is one fact an organization keeps about its people: a
// department, a location, a grade, a unit. Its projects share it: a key
// means the same thing in every one.
//
// An administrator defines it; each person's value is in WorkflowUser.Fields
// under Key. A process refers to a field by its key, so the key cannot change
// once the field exists; the label can.
type PersonField struct {
	ID uuid.UUID `json:"id"`
	// OrganizationID is the organization whose field it is.
	OrganizationID uuid.UUID `json:"organization_id,omitzero"`
	// Project is the project the field was made in, if it was made in one
	// that still exists.
	Project *Project `json:"project,omitzero"`
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	// Options is what a choice field allows, in order. The order matters:
	// "Grade is at or above Manager" reads it.
	Options  []string `json:"options,omitzero"`
	Position int      `json:"position"`
	// Visibility is who may read people's values for the field. Empty, as
	// every field defined before it existed, everyone who may read People.
	Visibility FieldVisibility `json:"visibility,omitzero"`
}

// Who may read people's values for a field.
const (
	// VisibleToEveryone is everyone who may read People. The default.
	VisibleToEveryone = "everyone"
	// VisibleToDesigners is designers and administrators.
	VisibleToDesigners = "designers"
	// VisibleToAdmins is administrators alone.
	VisibleToAdmins = "admins"
	// VisibleToRoles is administrators and the holders of Roles.
	VisibleToRoles = "roles"
)

// FieldVisibility is who may read people's values for a field, such as a
// salary band. Rules route by the field whoever may read it: a value hidden
// from a reader is left out of what People answers them, out of the starter
// a run records, and, unless ShowInMatches, out of the words a match is
// described in.
type FieldVisibility struct {
	// Who is one of the VisibleTo constants; empty means VisibleToEveryone.
	Who string `json:"who,omitzero"`
	// Roles are the roles that may read the values, for VisibleToRoles.
	Roles []string `json:"roles,omitzero"`
	// ShowInMatches puts the values in the words that say who a task was
	// offered to and why: on the timeline, in Try it and in "who would get
	// this step". Off, those say "hidden" in their place.
	ShowInMatches bool `json:"show_in_matches,omitzero"`
}

// Restricted reports whether some readers of People may not read the
// field's values.
func (v FieldVisibility) Restricted() bool {
	return v.Who != "" && v.Who != VisibleToEveryone
}

// VisibleTo reports whether somebody holding roles may read the values. An
// administrator always may.
func (v FieldVisibility) VisibleTo(roles []string) bool {
	has := func(want string) bool {
		for _, role := range roles {
			if strings.EqualFold(role, want) {
				return true
			}
		}
		return false
	}
	if !v.Restricted() || has(RoleAdmin) {
		return true
	}
	switch v.Who {
	case VisibleToDesigners:
		return has(RoleDesigner)
	case VisibleToRoles:
		for _, role := range v.Roles {
			if has(role) {
				return true
			}
		}
	}
	return false
}

// HiddenFrom is the keys of the fields whose values somebody holding roles
// may not read.
func HiddenFrom(fields []PersonField, roles []string) []string {
	var out []string
	for _, field := range fields {
		if !field.Visibility.VisibleTo(roles) {
			out = append(out, field.Key)
		}
	}
	return out
}
