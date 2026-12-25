package entities

import "github.com/google/uuid"

// The bounds of a role, the widths of its columns.
const (
	MaxRoleNameLength        = 80
	MaxRoleDescriptionLength = 500
	// MaxRolesPerOrganization keeps an organization's roles to a list a
	// person can pick from.
	MaxRolesPerOrganization = 500
	// MaxRolesPerPerson bounds how many roles one person is given in one
	// call, so a request cannot ask for an unbounded number of rows.
	MaxRolesPerPerson = 50
)

// WorkflowRole is what somebody can be given work as, across units:
// Approver, Buyer, Invoice checker. It grants nothing; a step can match
// people on it.
type WorkflowRole struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitzero"`
	// Holders counts the people who hold it.
	Holders int `json:"holders"`
}

// RoleChange renames a role or changes its description. A nil field is left
// as it is.
type RoleChange struct {
	Name        *string `json:"name,omitzero"`
	Description *string `json:"description,omitzero"`
}
