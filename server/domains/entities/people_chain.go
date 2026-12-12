package entities

// ChainPerson is one person in a reporting chain: a manager above somebody,
// or a report below them.
type ChainPerson struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name,omitzero"`
	// Level is how far from the person asked about: 1 is the direct manager
	// or a direct report.
	Level int `json:"level"`
	// Active is false for somebody deactivated who is still named in the
	// chain, so a chain through them is visible and can be fixed.
	Active bool `json:"active"`
}

// PeopleChain is the people above or below somebody, by a person field
// such as reports_to.
type PeopleChain struct {
	// Field is the person field followed.
	Field string `json:"field"`
	// People are in order of Level, then username.
	People []ChainPerson `json:"people"`
	// Ends says why the chain stops short of where it would go, when it
	// does: a name nobody in People has, a loop, or the depth limit.
	Ends string `json:"ends,omitzero"`
}
