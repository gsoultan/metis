package peoplemerge

import "github.com/google/uuid"

// The reasons records are put together, strongest first.
const (
	// ByExternalID: the same id in the customer's own application.
	ByExternalID = "external_id"
	// ByUsername: the same username, ignoring case.
	ByUsername = "username"
	// ByEmail: the same email address, ignoring case.
	ByEmail = "email"
)

// Group is a set of records that are probably one person.
type Group struct {
	// Records are the records, oldest id first.
	Records []Record
	// Reason is the strongest reason any two of them were put together.
	Reason string
	// Conflicts names what the records disagree on: "username", "email",
	// "external_id", "display_name", or "field:<key>" for a person field
	// whose values differ. Merging must settle each.
	Conflicts []string
}

// IDs returns the group's record ids, in order.
func (g Group) IDs() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(g.Records))
	for _, r := range g.Records {
		ids = append(ids, r.ID)
	}
	return ids
}
