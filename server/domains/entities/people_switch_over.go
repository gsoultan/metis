package entities

import "github.com/google/uuid"

// DirectoryGap is a name a project's work uses that its People directory does
// not have: a person nobody added, or a group nobody made.
//
// It is what has to be filled before Users stop doing tasks. A User whose
// username a task names is doing that task today; once the switch-over window
// closes, nobody is.
type DirectoryGap struct {
	Name string `json:"name"`
	// Kind is "person" for an assignee or a candidate user, "group" for a
	// candidate group.
	Kind string `json:"kind"`
	// OpenTasks counts the project's open tasks that name it.
	OpenTasks int `json:"open_tasks"`
	// Models are the keys of the project's live process models that name it.
	Models []string `json:"models,omitzero"`
	// HasAccount says a User of this name is in the project's organization, so
	// the person can be added from their account. DisplayName and Email are
	// the account's.
	HasAccount  bool   `json:"has_account,omitzero"`
	DisplayName string `json:"display_name,omitzero"`
	Email       string `json:"email,omitzero"`
	// HasPlatformGroup says the organization has a group of this name, and
	// Members are its members' usernames: who the People group would hold.
	HasPlatformGroup bool     `json:"has_platform_group,omitzero"`
	Members          []string `json:"members,omitzero"`
}

// DirectoryGapImport is what adding the gaps to the directory did.
type DirectoryGapImport struct {
	// People counts the people added from Users' accounts.
	People int `json:"people"`
	// Groups counts the People groups made from the organization's groups.
	Groups int `json:"groups"`
	// Skipped names what was asked for and not added, with why.
	Skipped []ImportProblem `json:"skipped,omitzero"`
}

// The kinds of thing that can still need a person, so People can say why
// somebody is kept rather than cleaned up.
const (
	// PersonUseOpenTask is an open task they hold, are offered or delegated.
	PersonUseOpenTask = "open_task"
	// PersonUseModel is a live process model that names them on a step.
	PersonUseModel = "model"
	// PersonUseDecision is a live decision table that names them in a rule.
	PersonUseDecision = "decision"
	// PersonUsePerson is another person whose person field names them, such
	// as the one they report to.
	PersonUsePerson = "person"
	// PersonUseRun is a run they started that has not finished, which may
	// still give work back to its starter.
	PersonUseRun = "run"
)

// PersonUse is one thing in a project that still needs a person.
type PersonUse struct {
	// Kind is one of the PersonUse kinds.
	Kind string `json:"kind"`
	// Name says which: a model or decision key, another person's username or
	// a task's name. Empty for runs, which are counted.
	Name string `json:"name,omitzero"`
	// Count is how many of them, for open tasks and runs.
	Count int `json:"count,omitzero"`
}

// PersonUsage is one of a project's people and what still needs them. A
// person with no uses can be cleaned up: nothing in the project would lose
// somebody it names.
type PersonUsage struct {
	ID          uuid.UUID   `json:"id"`
	Username    string      `json:"username"`
	DisplayName string      `json:"display_name,omitzero"`
	Active      bool        `json:"active"`
	Uses        []PersonUse `json:"uses"`
}

// PeopleCleanUp is what cleaning up a project's People did.
type PeopleCleanUp struct {
	// Removed are the usernames taken out of the project's People.
	Removed []string `json:"removed"`
	// Kept are the people asked for and left, with why: something came to
	// need them since the list was read, or the removal was refused.
	Kept []KeptPerson `json:"kept,omitzero"`
}

// KeptPerson is somebody a clean-up left in People, and why.
type KeptPerson struct {
	ID       uuid.UUID   `json:"id"`
	Username string      `json:"username,omitzero"`
	Why      string      `json:"why"`
	Uses     []PersonUse `json:"uses,omitzero"`
}
