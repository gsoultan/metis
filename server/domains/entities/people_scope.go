package entities

import "github.com/google/uuid"

// The ways a project can say which of its organization's people it gives
// work to.
const (
	// PeopleScopeEveryone is everybody in the organization.
	PeopleScopeEveryone = "everyone"
	// PeopleScopeGroups is the people in the chosen groups and in the groups
	// inside them, and the people chosen by name.
	PeopleScopeGroups = "groups"
	// PeopleScopeUnits is PeopleScopeGroups by the name people see: a request
	// may say it, and it is kept as PeopleScopeGroups.
	PeopleScopeUnits = "units"
	// PeopleScopePicked is the people chosen by name. A person made in the
	// project is chosen when they are made.
	PeopleScopePicked = "picked"
)

// PeopleScope is which of the organization's people a project can give work
// to: who its inbox, people matches and People sign-in can reach.
type PeopleScope struct {
	Mode string `json:"mode"`
	// Groups are the chosen groups, in groups mode. They are kept in picked
	// mode too, so switching back and forth loses nothing, but only groups
	// mode reads them.
	Groups []uuid.UUID `json:"groups"`
	// People are the people chosen by name, in picked and groups mode.
	People []uuid.UUID `json:"people"`
}

// PeopleScopeImpact is what a change of scope does, worked out before it is
// made so an administrator sees it first.
type PeopleScopeImpact struct {
	Scope PeopleScope `json:"scope"`
	// Before and After count the people the project can give work to.
	Before int `json:"before"`
	After  int `json:"after"`
	// Added counts the people the change lets in.
	Added int `json:"added"`
	// LeftOut are the people the change takes out, up to the first
	// MaxPeopleScopeLeftOut by username; LeftOutCount counts all of them.
	LeftOut      []PersonRef `json:"left_out"`
	LeftOutCount int         `json:"left_out_count"`
	// OpenTasks counts the project's tasks claimed by, or waiting on, a
	// person the change takes out. They are not moved: they stay with that
	// person until somebody hands them over.
	OpenTasks int `json:"open_tasks"`
	// Applied says whether the change was made, or only worked out.
	Applied bool `json:"applied"`
}

// MaxPeopleScopeLeftOut bounds the people a scope impact names.
const MaxPeopleScopeLeftOut = 50

// PersonRef names a person without the rest of their record.
type PersonRef struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name,omitzero"`
}
