package entities

import "github.com/google/uuid"

// PersonProject is a project that gives a signed-in person work: their home
// project, another project of their organization that picked them, or a
// project of an organization they are shared with.
type PersonProject struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Organization OrganizationRef `json:"organization"`
	// Home is the project the person signs in to.
	Home bool `json:"home,omitzero"`
	// Open counts the tasks they hold there or are offered.
	Open int `json:"open"`
}
