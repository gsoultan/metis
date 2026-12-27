package entities

import "github.com/google/uuid"

// ProjectRef names a project where a list shows where something is used,
// without the rest of the project.
type ProjectRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}
