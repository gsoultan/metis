package entities

import "github.com/google/uuid"

// SharedConfirmation is an administrator's answer to "is this one of the
// people shared with you?" for one row of a directory import.
//
// An email or a username is only a hint across organizations: each
// organization can have its own address for somebody, and the same name can
// be two people. So an import never links a row to a shared person on a hint
// alone. It asks, and a confirmation answers for the row whose source
// username is Username and the shared person PersonID it was offered.
type SharedConfirmation struct {
	// Username is the row's username as the source gives it.
	Username string `json:"username"`
	// PersonID is the shared person the check offered for the row. An answer
	// about anybody else is ignored, and the row is asked about again.
	PersonID uuid.UUID `json:"person_id"`
	// Same says the row is that person. False says it is somebody else, who
	// is then imported as a new person of the organization.
	Same bool `json:"same"`
}

// SharedCandidate is the shared person a check offers for a row to confirm.
type SharedCandidate struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name,omitzero"`
	// Email is their address at their home organization.
	Email string          `json:"email,omitzero"`
	From  OrganizationRef `json:"from"`
	// Hint is what the row has in common with them: username, email, or
	// both.
	Hint string `json:"hint"`
	// SameUsername says the row cannot be somebody else: tasks name people
	// by username, so two people of one name cannot both be reached.
	SameUsername bool `json:"same_username,omitzero"`
}
