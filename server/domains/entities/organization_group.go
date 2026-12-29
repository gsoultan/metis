package entities

import (
	"time"

	"github.com/google/uuid"
)

// The parts a person can have in a group.
const (
	// GroupRoleMember is somebody in the group.
	GroupRoleMember = "member"
	// GroupRoleHead leads it: who "the head of the starter's department"
	// finds. A group can have more than one.
	GroupRoleHead = "head"
)

// MaxGroupKindLength bounds a group's kind, the width of its column.
const MaxGroupKindLength = 40

// OrganizationGroup is one of an organization's groups as the organization's
// People pages show it: where it sits, what kind it is and who leads it.
type OrganizationGroup struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Kind is a label such as Division, Department or Team. Empty for none.
	Kind string `json:"kind,omitzero"`
	// ParentID is the group this one sits in; nil at the top.
	ParentID *uuid.UUID `json:"parent_id,omitzero"`
	// ProjectID is the project the group was made in, and nil for a group
	// made at the organization level.
	ProjectID *uuid.UUID `json:"project_id,omitempty"`
	// Members counts the people in the group itself, not in groups inside it.
	Members int         `json:"members"`
	Heads   []PersonRef `json:"heads"`
	// FormerNames are the names the group had before it was renamed, which
	// a process may still name it by. Alphabetical.
	FormerNames []string `json:"former_names"`
}

// MaxGroupNameLength bounds a group's name, the width of its column.
const MaxGroupNameLength = 255

// NewGroup is a group to make at the organization level.
type NewGroup struct {
	// Name is what a process names in its candidate groups. No other group
	// of the organization may have it.
	Name        string `json:"name"`
	Kind        string `json:"kind,omitzero"`
	Description string `json:"description,omitzero"`
	// Parent is the group it sits in; nil for the top.
	Parent *uuid.UUID `json:"parent_id,omitzero"`
}

// GroupChange is a change to a group's name, where it sits or what kind it
// is. A nil field is left as it is.
type GroupChange struct {
	// Name renames the group. The old name becomes a former name, so a
	// process that names it still finds the group.
	Name *string `json:"name,omitzero"`
	// Kind sets the kind; an empty string clears it.
	Kind *string `json:"kind,omitzero"`
	// Parent moves the group: into the group named, or with ToTop to the top.
	Parent *uuid.UUID `json:"parent_id,omitzero"`
	ToTop  bool       `json:"to_top,omitzero"`
}

// GroupMember is a person's part in one group.
type GroupMember struct {
	Person PersonRef `json:"person"`
	Role   string    `json:"role"`
	// Main says this is the person's main group: the one "the starter's
	// department" means. A person has at most one in an organization.
	Main bool `json:"main"`
	// Title is what they are called in this group, and ReportsTo who they
	// report to in it: the group is one of their positions.
	Title      string     `json:"title,omitzero"`
	ReportsTo  *PersonRef `json:"reports_to,omitzero"`
	ValidFrom  *time.Time `json:"valid_from,omitzero"`
	ValidUntil *time.Time `json:"valid_until,omitzero"`
	Held       bool       `json:"held"`
}

// OrganizationPerson is one of an organization's people as the
// organization's People page lists them: who they are, which groups they are
// in and their person field values.
type OrganizationPerson struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name,omitzero"`
	Email       string    `json:"email,omitzero"`
	ExternalID  string    `json:"external_id,omitzero"`
	Active      bool      `json:"active"`
	// ProjectID is the project the person was made in. Empty for somebody
	// another organization shares: their home is not this organization's to
	// see.
	ProjectID *uuid.UUID `json:"project_id,omitzero"`
	// SharedFrom is the home organization of somebody another organization
	// shares with this one; nil for the organization's own people.
	SharedFrom *OrganizationRef `json:"shared_from,omitzero"`
	// Groups are the groups the person is in, by id; MainGroup is the one
	// marked main, if any.
	Groups    []uuid.UUID `json:"groups"`
	MainGroup *uuid.UUID  `json:"main_group,omitzero"`
	// Positions are the person's place in each of those groups, by group
	// name, and Roles the names of the roles they hold, alphabetically.
	Positions []PersonPosition `json:"positions"`
	Roles     []string         `json:"roles"`
	// FormerNames are the usernames the person had before they were renamed,
	// which a process may still name them by. Alphabetical.
	FormerNames []string `json:"former_names"`
	// ReportsTo is who they report to in their main position: the manager
	// a rule means by "the starter's manager". Nil for nobody.
	ReportsTo *PersonRef `json:"reports_to,omitzero"`
	// Projects are the organization's projects that can give them work, by
	// name: what each project's people scope lets in, not where the record
	// was made.
	Projects []ProjectRef `json:"projects"`
	// Fields are the person's values for the organization's person fields,
	// keyed by the field's key: grade, location. Only the values the caller
	// may read are listed. For somebody another organization shares they
	// are the values this organization keeps on the share, never their
	// home's.
	Fields map[string]string `json:"fields,omitzero"`
	// Link is, for somebody another organization shares with this one, what
	// this organization recorded to find them: its own id and email for
	// them, and who linked them, when and how. Nil for its own people.
	Link *SharedLink `json:"link,omitzero"`
	// Elsewhere are, for the organization's own people, their places in the
	// organizations it shares them with: that organization's id and email
	// for them and their positions there, read only. Only their home sees
	// them; each of those organizations sees its own.
	Elsewhere []PositionsElsewhere `json:"elsewhere,omitzero"`
}

// SharedLink is what an organization recorded to find somebody another
// organization shares with it. LinkedAt is nil until an import first
// recorded its id or email for them.
type SharedLink struct {
	ExternalID string     `json:"external_id,omitzero"`
	Email      string     `json:"email,omitzero"`
	LinkedAt   *time.Time `json:"linked_at,omitzero"`
	LinkedBy   string     `json:"linked_by,omitzero"`
	LinkedVia  string     `json:"linked_via,omitzero"`
}

// PositionsElsewhere is one of a person's places in an organization their
// home shares them with, as their home sees it. Who those positions report
// to is that organization's business, so it is left out.
type PositionsElsewhere struct {
	Organization OrganizationRef  `json:"organization"`
	ExternalID   string           `json:"external_id,omitzero"`
	Email        string           `json:"email,omitzero"`
	Positions    []PersonPosition `json:"positions"`
}

// DuplicatePeople is a set of an organization's person records that are
// probably one person, made once in each of several projects.
type DuplicatePeople struct {
	// Reason is the strongest thing they share: "external_id", "username"
	// or "email".
	Reason string `json:"reason"`
	// Conflicts names what the records disagree on, which merging them has
	// to settle: "username", "email", "external_id", "display_name" or
	// "field:<key>".
	Conflicts []string          `json:"conflicts"`
	People    []DuplicatePerson `json:"people"`
}

// DuplicatePerson is one record of a DuplicatePeople set.
type DuplicatePerson struct {
	PersonRef
	Email      string    `json:"email,omitzero"`
	ExternalID string    `json:"external_id,omitzero"`
	ProjectID  uuid.UUID `json:"project_id"`
}

// MaxPeopleMerged bounds how many records one merge folds into the kept one.
const MaxPeopleMerged = 20

// PeopleMerge folds records that are one person into one of them.
type PeopleMerge struct {
	// Keep is the record that stays.
	Keep uuid.UUID `json:"keep"`
	// Merge are the records folded into it. They must share its username.
	Merge []uuid.UUID `json:"merge"`
}

// PeopleMergeResult says what a merge does, or did.
type PeopleMergeResult struct {
	Kept   PersonRef   `json:"kept"`
	Merged []PersonRef `json:"merged"`
	// Filled names what the kept record had empty and takes from a merged
	// one: "display_name", "email", "external_id", "password" or
	// "field:<key>".
	Filled []string `json:"filled"`
	// Dropped names what a merged record had that differs from the kept one
	// and is not kept. Merging loses these values.
	Dropped []string `json:"dropped"`
	// Projects counts the projects that now list the kept record because a
	// merged one was theirs or on their list.
	Projects int `json:"projects"`
	// Groups counts the group memberships moved to the kept record.
	Groups int `json:"groups"`
	// Devices and APIKeys count the sign-in devices and API keys moved.
	Devices int `json:"devices"`
	APIKeys int `json:"api_keys"`
	// Applied is false for a dry run.
	Applied bool `json:"applied"`
}
