package entities

import "github.com/google/uuid"

// SharedPerson is somebody another organization shares with a project's
// organization, as that organization's directory import matches its rows
// against them.
//
// Only who they are crosses: their name, username, email and whether their
// home organization has them active. ExternalID and OrganizationEmail are not
// their home's but the receiving organization's own, recorded by an earlier
// import: one person can have another address in each organization.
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
	// OrganizationEmail is the address the receiving organization's
	// directory gives them, which may be its own and not Email. Empty until
	// one of its imports recorded it.
	OrganizationEmail string
}
