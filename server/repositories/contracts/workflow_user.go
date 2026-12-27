package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// WorkflowUserRepository stores the people a project's processes can assign
// work to.
//
// The first repository written against storm rather than GORM. It could be:
// the table is new, so there is no GORM implementation to keep in step with it
// while the rest of the port happens.
type WorkflowUserRepository interface {
	// ListByProject returns a project's participants, alphabetically by
	// username: at most limit of them, or all of them when limit is zero.
	ListByProject(ctx context.Context, projectID uuid.UUID, limit int) ([]entities.WorkflowUser, error)
	// ReportersOf returns, for each of the given people, the usernames of
	// the people who report to them in a position held now. Somebody nobody
	// reports to is left out.
	ReportersOf(ctx context.Context, managers []uuid.UUID) (map[uuid.UUID][]string, error)
	// ListByProjectPaged returns one page of a project's participants,
	// alphabetically by username, with how many there are in all. A search
	// keeps only those whose username, display name or email contains it.
	ListByProjectPaged(ctx context.Context, projectID uuid.UUID, search string, page Pagination) (Page[entities.WorkflowUser], error)
	GetByUsername(ctx context.Context, projectID uuid.UUID, username string) (entities.WorkflowUser, error)

	// Matching returns up to limit active participants of a project whose
	// person fields hold every value in exact, and whose username is
	// username when it is not empty, alphabetically by username. A non-nil
	// among keeps to the people with those ids: empty, nobody.
	Matching(ctx context.Context, projectID uuid.UUID, exact map[string]string, username string, among []uuid.UUID, limit int) ([]entities.WorkflowUser, error)
	// GetByExternalID finds the participant with that id in the customer's
	// own application. Nobody with it is not found.
	GetByExternalID(ctx context.Context, projectID uuid.UUID, externalID string) (entities.WorkflowUser, error)

	// SetFields applies changes to a participant's person-field values — a
	// value sets one, an empty value clears it — and returns them as they now
	// are. The changes have already been checked against the project's fields.
	// A participant outside the project is not found.
	SetFields(ctx context.Context, projectID, id uuid.UUID, changes map[string]string) (map[string]string, error)

	// ClearField removes a field's value from every participant of a
	// project: what deleting the field leaves behind.
	ClearField(ctx context.Context, projectID uuid.UUID, key string) error

	// SetPassword replaces a participant's credential and ends their People
	// sessions. A participant outside the project is not found.
	SetPassword(ctx context.Context, projectID, id uuid.UUID, passwordHash string) error
	// SetAway sets, or with nil clears, when one of the project's people is
	// away.
	SetAway(ctx context.Context, projectID, id uuid.UUID, away *entities.Away) error

	// ListGroups returns a project's People groups, by name.
	ListGroups(ctx context.Context, projectID uuid.UUID) ([]entities.WorkflowGroup, error)

	// Upsert writes one participant, replacing the row with the same username
	// in the same project if there is one. Its Fields, when it has any, are
	// applied as changes to the person's values (SetFields), not as all of
	// them: an import that maps two fields leaves the others alone.
	//
	// When the project has no record of that name and another project of
	// the organization does, that person is put on this project's list and
	// given the Fields; their name, email, external ID and active flag stay
	// as their home project has them. Two such records elsewhere are refused
	// as invalid until they are merged.
	//
	// Returns whether the row was created, so an import can report how many
	// people are new against how many it overwrote.
	Upsert(ctx context.Context, participant entities.WorkflowUser) (created bool, err error)

	// CountOpenTasksNaming reports how many of a project's open tasks name a
	// username, as assignee or candidate: what a rename would leave behind.
	CountOpenTasksNaming(ctx context.Context, projectID uuid.UUID, username string) (int, error)

	// Rename gives a participant a new username. With moveOpenTasks, the open
	// tasks naming the old one are readdressed to the new one in the same
	// transaction, and their number returned.
	Rename(ctx context.Context, projectID, id uuid.UUID, to string, moveOpenTasks bool) (moved int, err error)

	// EnsureGroup returns the named group for a project, creating it if the
	// project has no group of that name yet. Importing a directory that
	// mentions a team should not fail because nobody created the team first.
	EnsureGroup(ctx context.Context, projectID uuid.UUID, name string) (group entities.WorkflowGroup, created bool, err error)

	// AddToGroup puts a participant in a group. Adding somebody who is already
	// in it is not an error — an import that runs twice must not fail the
	// second time.
	AddToGroup(ctx context.Context, participantID, groupID uuid.UUID) error

	// GroupNamesOf answers the teams each named participant is in, by name and
	// alphabetically. Somebody in no team is absent from the map.
	GroupNamesOf(ctx context.Context, projectID uuid.UUID, participantIDs []uuid.UUID) (map[uuid.UUID][]string, error)

	// SetGroups makes a participant's teams exactly the named ones, creating
	// any the project does not have yet, in one transaction. Returns how many
	// teams were created. A participant outside the project is not found.
	SetGroups(ctx context.Context, projectID, participantID uuid.UUID, names []string) (created int, err error)

	// RemoveFromProject takes somebody out of a project's directory.
	//
	// People are the organization's, so this only takes them off the
	// project's list: they stay in the organization's People. A person the
	// project does not reach is not found. A person it reaches through its
	// groups or through everyone is refused as invalid: only changing the
	// project's people scope takes them out. Deleting a person is
	// OrganizationGroupRepository.DeletePerson.
	//
	// Their open tasks are untouched, because a task names its assignee rather
	// than referencing them — see TestATaskNamesItsAssigneeWithoutReferencingThem.
	RemoveFromProject(ctx context.Context, projectID, id uuid.UUID) error
}
