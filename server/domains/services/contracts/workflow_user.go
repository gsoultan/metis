package contracts

import (
	"context"
	"io"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// WorkflowUserService manages the people a project's processes can assign work
// to.
type WorkflowUserService interface {
	WorkflowUserPager
	PersonFieldService
	WorkflowRoleService
	FormerNameService

	// ListWorkflowUsers returns a project's participants, alphabetically by
	// username: at most limit of them, or all of them when limit is zero.
	ListWorkflowUsers(ctx context.Context, projectID uuid.UUID, limit int) ([]entities.WorkflowUser, error)

	// FindWorkflowUserByExternalID returns the person with that id in the
	// customer's own application: how a caller holding its own user id finds
	// the username Metis assigns work to.
	FindWorkflowUserByExternalID(ctx context.Context, projectID uuid.UUID, externalID string) (entities.WorkflowUser, error)

	// ListWorkflowGroups returns the project's People groups: the teams a step
	// can offer its task to.
	ListWorkflowGroups(ctx context.Context, projectID uuid.UUID) ([]entities.WorkflowGroup, error)

	// ImportWorkflowUsers reads a CSV of participants into a project.
	//
	// A bad row is reported and the rest still imports. All-or-nothing on a
	// five-hundred-row file fails at row four hundred and leaves whoever ran it
	// to work out which rows landed — the answer being none, which they then
	// have to take on trust.
	ImportWorkflowUsers(ctx context.Context, projectID uuid.UUID, csv io.Reader) (entities.ImportSummary, error)

	// SyncWorkflowUsersFromHTTP reads a directory from a JSON endpoint.
	//
	// Through the shared egress guard, because the address is caller-supplied:
	// without it this is a request the server makes to anywhere the caller
	// names, its own metadata service included.
	SyncWorkflowUsersFromHTTP(ctx context.Context, projectID uuid.UUID, url, method string) (entities.ImportSummary, error)

	// SyncWorkflowUsersFromPostgres reads a directory from a query against
	// another database.
	//
	// The most powerful of the three: it runs caller-supplied SQL against a
	// caller-supplied database. Validating the query cannot make that safe, so
	// the control is that reaching this is administrative.
	SyncWorkflowUsersFromPostgres(ctx context.Context, projectID uuid.UUID, dsn, query string) (entities.ImportSummary, error)

	// ImportDirectory reads a directory into a project from a file, an
	// endpoint or a database query, matching people on their external ID and
	// then their username. A bad row is reported and the rest still imports.
	// A database query needs the Query author role or an administrator.
	ImportDirectory(ctx context.Context, projectID uuid.UUID, req entities.DirectoryImport) (entities.ImportSummary, error)

	// CheckDirectoryImport works out what ImportDirectory would do with the
	// same request — who is new, who changes, who was renamed and which rows
	// cannot be imported and why — and writes nothing.
	CheckDirectoryImport(ctx context.Context, projectID uuid.UUID, req entities.DirectoryImport) (entities.ImportCheck, error)

	// RemoveWorkflowUser takes somebody out of a project's directory.
	//
	// Their open tasks stay where they are. A task names its assignee rather
	// than referencing them, so work in an inbox does not disappear because the
	// person left — it stays for whoever picks it up, which is what an operator
	// needs when somebody leaves mid-approval.
	RemoveWorkflowUser(ctx context.Context, projectID, id uuid.UUID) error

	// SetWorkflowUserGroups makes a person's teams exactly the named ones:
	// teams left out are left, teams the project does not have yet are
	// created. Open tasks are untouched; who can claim one offered to a team
	// is read when they try.
	SetWorkflowUserGroups(ctx context.Context, projectID, id uuid.UUID, groups []string) (entities.GroupsChange, error)

	// SetWorkflowUserAway sets, or with nil clears, when one of the
	// project's people is away. Rules that skip people who are away read it.
	SetWorkflowUserAway(ctx context.Context, projectID, id uuid.UUID, away *entities.Away) error

	// ManagersOf follows a person field such as reports_to up from one of
	// the project's people, to the top. Empty field means reports_to.
	ManagersOf(ctx context.Context, projectID, id uuid.UUID, field string) (entities.PeopleChain, error)

	// ReportsOf lists the people below one of the project's people by a
	// person field such as reports_to, down to depth levels; 0 is every one.
	ReportsOf(ctx context.Context, projectID, id uuid.UUID, field string, depth int) (entities.PeopleChain, error)

	// SetWorkflowUserPassword gives a person in the project's directory a new
	// password for the People login, ending the sessions they had.
	SetWorkflowUserPassword(ctx context.Context, projectID, id uuid.UUID, password string) error

	// PeopleScope returns which of the organization's people the project
	// can give work to.
	PeopleScope(ctx context.Context, projectID uuid.UUID) (entities.PeopleScope, error)

	// SetPeopleScope works out what a new scope would change and, unless
	// dryRun, makes it. Open tasks are not moved: a task held by somebody the
	// change leaves out stays theirs until it is handed over.
	SetPeopleScope(ctx context.Context, projectID uuid.UUID, scope entities.PeopleScope, dryRun bool) (entities.PeopleScopeImpact, error)

	// ListOrganizationGroups lists an organization's groups with where each
	// sits, its kind and its heads.
	ListOrganizationGroups(ctx context.Context, organizationID uuid.UUID) ([]entities.OrganizationGroup, error)

	// OrganizationGroupMembers lists the people in one group, by username.
	OrganizationGroupMembers(ctx context.Context, organizationID, groupID uuid.UUID) ([]entities.GroupMember, error)

	// CreateOrganizationGroup makes a group that belongs to the organization
	// and no one project, so every project of it can name the group.
	CreateOrganizationGroup(ctx context.Context, organizationID uuid.UUID, group entities.NewGroup) (entities.OrganizationGroup, error)

	// DeleteOrganizationGroup removes a group. It is refused while a project
	// gives work to it through its people scope or an unclaimed task is
	// offered to it.
	DeleteOrganizationGroup(ctx context.Context, organizationID, groupID uuid.UUID) error

	// ChangeOrganizationGroup sets a group's kind or moves it inside another
	// group, or to the top.
	ChangeOrganizationGroup(ctx context.Context, organizationID, groupID uuid.UUID, change entities.GroupChange) (entities.OrganizationGroup, error)

	// SetOrganizationGroupMember puts a person in a group, or changes their
	// position in it: member or head, main or not, their title, who they
	// report to there and the dates it is held between.
	SetOrganizationGroupMember(ctx context.Context, organizationID, groupID, personID uuid.UUID, position entities.Position) error

	// RemoveOrganizationGroupMember takes a person out of a group.
	RemoveOrganizationGroupMember(ctx context.Context, organizationID, groupID, personID uuid.UUID) error

	// PageOrganizationPeople returns one page of an organization's people,
	// with the groups each is in.
	PageOrganizationPeople(ctx context.Context, organizationID uuid.UUID, search string, page repocontracts.Pagination) (repocontracts.Page[entities.OrganizationPerson], error)

	// FindDuplicatePeople lists the sets of an organization's person records
	// that are probably one person. It changes nothing.
	FindDuplicatePeople(ctx context.Context, organizationID uuid.UUID) ([]entities.DuplicatePeople, error)

	// MergeOrganizationPeople folds records that are one person into one of
	// them. With dryRun it says what the merge would do and changes nothing.
	MergeOrganizationPeople(ctx context.Context, organizationID uuid.UUID, merge entities.PeopleMerge, dryRun bool) (entities.PeopleMergeResult, error)

	// DeleteOrganizationPerson removes a person from the organization, and so
	// from every project and group. Removing somebody from one project only
	// takes them off that project; this is the one way to delete them.
	DeleteOrganizationPerson(ctx context.Context, organizationID, personID uuid.UUID) error

	// SharePerson shares one of the organization's own people with another
	// organization, which must accept before they appear there.
	SharePerson(ctx context.Context, organizationID, personID, to uuid.UUID) (entities.PersonShare, error)
	// ListPersonShares lists the organization's shares, both ways.
	ListPersonShares(ctx context.Context, organizationID uuid.UUID) (entities.PersonShares, error)
	// AcceptPersonShare takes a share made with the organization.
	AcceptPersonShare(ctx context.Context, organizationID, shareID uuid.UUID) (entities.PersonShare, error)
	// EndPersonShare ends a share from either side; with dryRun it says what
	// ending it would take and changes nothing.
	EndPersonShare(ctx context.Context, organizationID, shareID uuid.UUID, dryRun bool) (entities.ShareEnding, error)
	// UnlinkSharedPerson forgets the organization's own id and email for
	// somebody another organization shares with it, so its next import asks
	// whether a row is them again.
	UnlinkSharedPerson(ctx context.Context, organizationID, personID uuid.UUID) error

	// ShareUnit shares one of the organization's units with another
	// organization: once it accepts, everybody in the unit and the units
	// inside it is shared, and stays shared while they are in it.
	ShareUnit(ctx context.Context, organizationID, unitID, to uuid.UUID) (entities.UnitShare, error)
	// ListUnitShares lists the organization's unit shares, both ways.
	ListUnitShares(ctx context.Context, organizationID uuid.UUID) (entities.UnitShares, error)
	// AcceptUnitShare takes a unit share made with the organization.
	AcceptUnitShare(ctx context.Context, organizationID, shareID uuid.UUID) (entities.UnitShare, error)
	// EndUnitShare ends a unit share from either side; with dryRun it says
	// what ending it would take and changes nothing.
	EndUnitShare(ctx context.Context, organizationID, shareID uuid.UUID, dryRun bool) (entities.UnitShareEnding, error)
}
