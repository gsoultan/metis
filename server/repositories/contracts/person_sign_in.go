package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PersonSignInRepository reads what signing a person in needs from the
// project directory: their password hash, and when their credentials last
// changed.
//
// Apart from WorkflowUserRepository so that the hash is reachable from the
// sign-in and from nothing else that lists or imports people.
type PersonSignInRepository interface {
	// GetForSignIn returns a live participant of the project by username, with
	// their password hash, empty when none is set. apierr.ErrNotFound when the
	// project has nobody of that name.
	GetForSignIn(ctx context.Context, projectID uuid.UUID, username string) (entities.WorkflowUser, string, error)

	// GetSession returns a live participant by id, with the moment their
	// credentials last changed (zero when never). A token issued before it no
	// longer signs them in. apierr.ErrNotFound when there is nobody live with
	// that id.
	GetSession(ctx context.Context, id uuid.UUID) (entities.WorkflowUser, time.Time, error)
}

// PeopleDirectoryRepository reads the People directory as task work needs
// it: which groups a person is in, which decides the pool tasks they may take,
// and who a task names, which decides who is sent a link to it.
//
// Never a password hash: that is PersonSignInRepository's alone.
type PeopleDirectoryRepository interface {
	// GroupsOf returns the live groups a participant belongs to that the
	// project can name: its own, and its organization's. A group of another
	// organization the person is shared with is never one of them here.
	GroupsOf(ctx context.Context, participantID, projectID uuid.UUID) ([]entities.WorkflowGroup, error)

	// Reaches reports whether the project can give the person work now.
	Reaches(ctx context.Context, projectID, personID uuid.UUID) (bool, error)

	// ProjectsOf returns the projects that can give the person work: their
	// home project first, then the other projects of their organization and
	// of the organizations that accepted them, by organization and name.
	// Open is left for the caller.
	ProjectsOf(ctx context.Context, personID uuid.UUID) ([]entities.PersonProject, error)

	// Named returns the live participant of the project a task names by
	// username. apierr.ErrNotFound when the project has nobody of that name.
	Named(ctx context.Context, projectID uuid.UUID, username string) (entities.WorkflowUser, error)

	// Participant returns a live participant by id. apierr.ErrNotFound when
	// there is nobody live with that id.
	Participant(ctx context.Context, id uuid.UUID) (entities.WorkflowUser, error)

	// MembersOf returns the live members of the project's group a task names,
	// by its name or its id. None when the project has no such group.
	MembersOf(ctx context.Context, projectID uuid.UUID, group string) ([]entities.WorkflowUser, error)

	// GroupTree returns the live groups of the project's organization, each
	// marked with whether the project can name it.
	GroupTree(ctx context.Context, projectID uuid.UUID) ([]entities.GroupNode, error)

	// MembershipsIn returns who is in the groups, and as what.
	MembershipsIn(ctx context.Context, groups []uuid.UUID) ([]entities.GroupMembership, error)

	// MembershipsOf returns the groups a person is in, and as what.
	MembershipsOf(ctx context.Context, personID uuid.UUID) ([]entities.GroupMembership, error)

	// PositionsIn returns the positions a person holds now in the groups the
	// project can name, with each group's name and kind.
	PositionsIn(ctx context.Context, personID, projectID uuid.UUID) ([]entities.TaskPosition, error)

	// AddressesIn returns the address the project's organization recorded
	// for each of the people it is shared, for those it recorded one for.
	// Its own people, and shared people it has no address for, are absent.
	AddressesIn(ctx context.Context, projectID uuid.UUID, people []uuid.UUID) (map[uuid.UUID]string, error)
}
