package entities

import (
	"time"

	"github.com/google/uuid"
)

// WorkflowUser is somebody a process can assign work to.
//
// Scoped to a project and unique within it: two projects naming an approver
// "ada" mean two different people. It carries no roles — what a participant may
// do is decided by the process that names them, and access control lives on the
// platform account, which is a different population.
type WorkflowUser struct {
	ID      uuid.UUID `json:"id"`
	Project *Project  `json:"project,omitzero"`

	Username string `json:"username"`
	// ExternalID is this person's id in the customer's own application. A
	// directory import recognises them by it, so a rename there is a rename
	// here rather than a second person. Unique within the project when set.
	ExternalID  string `json:"external_id,omitzero"`
	DisplayName string `json:"display_name,omitzero"`
	Email       string `json:"email,omitzero"`

	// Active is how somebody stops receiving work without deleting the record
	// of what they did.
	Active bool `json:"active"`

	// Fields is the person's value for each of the project's person fields,
	// keyed by the field's key: department, location, grade. Admin data. See
	// PersonField.
	Fields map[string]string `json:"fields,omitzero"`

	// HasCredentials reports whether this participant can sign in yet. A
	// directory imported from a CSV is five hundred names, not five hundred
	// passwords, so a participant routinely exists before they can log in.
	//
	// The hash itself never leaves the repository.
	HasCredentials bool `json:"has_credentials"`

	// Groups names the teams this person is in, alphabetically: what a task's
	// candidate groups are matched against. Filled where the directory is
	// listed for people to read, not on every internal read.
	Groups []string `json:"groups,omitzero"`

	// Positions are the person's positions in the organization's units, and
	// Roles the names of the roles they hold. Filled where People is listed
	// and where a rule reads people, not on every internal read.
	Positions []PersonPosition `json:"positions,omitzero"`
	Roles     []string         `json:"roles,omitzero"`
	// DirectoryRoles are the roles of Roles a directory sync gave: the next
	// sync takes them away when the directory stops naming them.
	DirectoryRoles []string `json:"directory_roles,omitzero"`
	// SyncedFrom is the directory source that last wrote the person, and
	// SyncedAt when. Both empty for somebody only ever added by hand or by a
	// file.
	SyncedFrom *uuid.UUID `json:"synced_from,omitzero"`
	SyncedAt   *time.Time `json:"synced_at,omitzero"`

	// Away is a time the person is away, when one is set. A rule that skips
	// people who are away leaves them out of a task made inside it.
	Away *Away `json:"away,omitzero"`

	CreatedAt time.Time `json:"created_at,omitzero"`
}

// Away is a time somebody is away: on leave, out sick, travelling.
type Away struct {
	// From is when it starts. Zero means it already has.
	From time.Time `json:"from,omitzero"`
	// Until is when they are back.
	Until time.Time `json:"until"`
	// Note says why, for whoever reads People. Rules never read it.
	Note string `json:"note,omitzero"`
}

// AwayAt says whether the person is away at the moment t: inside From
// (inclusive) and Until (exclusive).
func (u WorkflowUser) AwayAt(t time.Time) bool {
	if u.Away == nil || !t.Before(u.Away.Until) {
		return false
	}
	return u.Away.From.IsZero() || !t.Before(u.Away.From)
}

// WorkflowGroup is a named set of participants a task can be offered to.
//
// Not a role: belonging to one grants nothing except the chance to claim work
// addressed to it.
type WorkflowGroup struct {
	ID          uuid.UUID `json:"id"`
	Project     *Project  `json:"project,omitzero"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitzero"`
}

// GroupsChange is what setting a person's teams did.
type GroupsChange struct {
	// Groups is the person's teams afterwards, alphabetically.
	Groups []string `json:"groups"`
	// Created counts the teams the project did not have before.
	Created int `json:"created"`
}

// ImportSummary is what an import of a participant directory did.
//
// Created and Updated are counted separately because they answer different
// questions: one says how many people are new, the other says how many rows
// overwrote somebody who was already there — which is the number worth checking
// when a file was meant to be additive.
type ImportSummary struct {
	Created int `json:"created"`
	// Updated counts the people whose name, address or active flag changed,
	// and the people given an external ID for the first time.
	Updated int `json:"updated"`
	// Unchanged counts the people the source named exactly as they were.
	Unchanged int `json:"unchanged,omitzero"`
	// Renamed counts the people found by external ID under another username.
	Renamed int `json:"renamed,omitzero"`
	// TasksMoved counts the open tasks readdressed to a renamed person's new
	// username.
	TasksMoved int `json:"tasks_moved,omitzero"`
	// Groups is how many groups had to be created to satisfy the file.
	Groups int `json:"groups"`
	// Deactivated is how many people the source stopped naming and was told to
	// stand down. Zero unless the source asks for it — an import leaves people
	// alone, because a partial file is not a statement about everybody it
	// omits.
	Deactivated int `json:"deactivated,omitzero"`
	// Linked counts the people another project of the organization already
	// had, put on this project's list rather than made a second time.
	Linked int `json:"linked,omitzero"`
	// Shared counts the rows that named somebody another organization
	// shares with this one: put on the project's list and in its groups,
	// never made again, and never changed, because their home organization
	// decides who they are.
	Shared int `json:"shared,omitzero"`
	// Confirm counts the rows left out because they may be somebody shared
	// with the organization and nobody has said whether they are. Each is
	// also a problem, with who they may be.
	Confirm int `json:"confirm,omitzero"`
	// Notes are rows that were imported but whose name, email or active flag
	// was not applied, because the person's home project decides them.
	Notes []ImportProblem `json:"notes,omitzero"`
	// Problems are the rows that were not imported, each with its line.
	Problems []ImportProblem `json:"problems,omitzero"`
	// Moved counts the people a directory put in another unit.
	Moved int `json:"moved,omitzero"`
	// Changes say, person by person, what a directory changed about where
	// people sit: their unit, title, manager and roles. At most
	// MaxImportChanges are kept; ChangesCut says more were made.
	Changes    []ImportChange `json:"changes,omitzero"`
	ChangesCut bool           `json:"changes_cut,omitzero"`
}

// MaxImportChanges bounds the changes one sync reports.
const MaxImportChanges = 200

// ImportChange is one thing a sync changed about one person.
type ImportChange struct {
	Username string `json:"username"`
	Change   string `json:"change"`
}

// ImportProblem is one row that could not be imported, and why.
type ImportProblem struct {
	Line     int    `json:"line"`
	Username string `json:"username,omitzero"`
	Reason   string `json:"reason"`
}

// DirectoryImport says where a directory is read from and how.
//
// One shape for the three sources, because the caller is answering one
// question — where does this list come from — and an import and its check
// take the same answer.
type DirectoryImport struct {
	// Kind is csv, http or postgres.
	Kind string

	// CSV is an uploaded file's contents.
	CSV []byte

	// An endpoint, and the headers that authenticate the call. Headers are
	// never returned.
	URL     string
	Method  string
	Headers map[string]string

	// A query against another database. The DSN carries a password and is
	// never returned.
	DSN   string
	Query string

	// Mapping names the source's fields the way Metis reads them, keyed by
	// Metis's name.
	Mapping map[string]string

	// MoveOpenTasks lets a rename carry the open tasks naming the old username
	// over to the new one. Without it, a rename that would leave open tasks
	// behind is not applied, and is reported.
	MoveOpenTasks bool

	// Confirmations answer, row by row, whether a row is the shared person
	// a check offered for it. A row with none is left out and reported.
	Confirmations []SharedConfirmation
}

// ImportCheck is what importing a directory would do, worked out without
// writing anything.
type ImportCheck struct {
	// Read is how many rows the source returned, usable or not.
	Read int `json:"read"`
	// Counts are the rows by outcome: new, unchanged, update, linked,
	// renamed, shared, confirm, conflict and invalid.
	Counts map[string]int `json:"counts"`
	// Fields are the names the source used, for matching columns.
	Fields []string `json:"fields"`
	// Sample is the first record as the source sent it.
	Sample map[string]string `json:"sample,omitzero"`
	// Rows are every row that is not unchanged, in source order, up to a
	// limit.
	Rows []CheckedRow `json:"rows"`
	// Truncated says Rows stopped at the limit.
	Truncated bool `json:"truncated,omitzero"`
}

// CheckedRow is one row of a check, and what importing it would do.
type CheckedRow struct {
	Line        int    `json:"line"`
	Outcome     string `json:"outcome"`
	Username    string `json:"username,omitzero"`
	ExternalID  string `json:"external_id,omitzero"`
	DisplayName string `json:"display_name,omitzero"`
	Email       string `json:"email,omitzero"`
	// Detail says what would change, or why the row cannot be imported.
	Detail string `json:"detail,omitzero"`
	// OpenTasks is, for a rename, how many open tasks name the old username.
	OpenTasks int `json:"open_tasks,omitzero"`
	// Candidate is, for a row to confirm, the shared person it may be.
	Candidate *SharedCandidate `json:"candidate,omitzero"`
	// Lines are every line that named the person, when the source lists
	// them once per position; Line is the first.
	Lines []int `json:"lines,omitzero"`
	// Positions are where the rows put the person, the main one first,
	// when the mapping names a unit.
	Positions []CheckedPosition `json:"positions,omitzero"`
}

// CheckedPosition is one position a checked person's rows give them.
type CheckedPosition struct {
	Unit      string `json:"unit"`
	Title     string `json:"title,omitzero"`
	ReportsTo string `json:"reports_to,omitzero"`
	Main      bool   `json:"main,omitzero"`
}
