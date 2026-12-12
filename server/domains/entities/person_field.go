package entities

import "github.com/google/uuid"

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

// PersonField is one fact a project keeps about its people: a department, a
// location, a grade, a unit.
//
// An administrator defines it; each person's value is in WorkflowUser.Fields
// under Key. A process refers to a field by its key, so the key cannot change
// once the field exists; the label can.
type PersonField struct {
	ID      uuid.UUID `json:"id"`
	Project *Project  `json:"project,omitzero"`
	Key     string    `json:"key"`
	Label   string    `json:"label"`
	Kind    string    `json:"kind"`
	// Options is what a choice field allows, in order. The order matters:
	// "Grade is at or above Manager" reads it.
	Options  []string `json:"options,omitzero"`
	Position int      `json:"position"`
}
