package peoplemerge

import "github.com/google/uuid"

// Record is one person record, as much of it as matching and the
// disagreements between records need.
type Record struct {
	ID          uuid.UUID
	ProjectID   uuid.UUID
	Username    string
	Email       string
	ExternalID  string
	DisplayName string
	Fields      map[string]string
}
