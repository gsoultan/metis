package entities

import "github.com/google/uuid"

// SharedPerson is somebody another organization shares with a project's
// organization, as that organization's directory import matches its rows
// against them.
//
// Only who they are crosses: their name, username, email and whether their
// home organization has them active. ExternalID is not their home's id for
// them but the receiving organization's own, recorded by an earlier import.
type SharedPerson struct {
	ID          uuid.UUID
	Username    string
	DisplayName string
	Email       string
	Active      bool
	// From is their home organization, which alone decides who they are.
	From OrganizationRef
	// ExternalID is the receiving organization's id for them, empty until
	// one of its imports matched them with a row that had one.
	ExternalID string
}
