package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PeopleSwitchOverService finds the names a project's work uses that its
// People directory does not have, and fills them from the organization's
// Users and groups, before Users stop doing tasks.
type PeopleSwitchOverService interface {
	// DirectoryGaps lists every name an open task or a live process model of
	// the project uses, as assignee, candidate user or candidate group, that
	// is not a person or a People group of the project. Expressions are left
	// out: who they name is known only when a task is made.
	DirectoryGaps(ctx context.Context, projectID uuid.UUID) ([]entities.DirectoryGap, error)

	// FillDirectoryGaps adds the named gaps to the project's People: a person
	// from the User account of that name, with no password; a group from the
	// organization's group of that name, with its members. A name that is not
	// a gap, or has nothing to be made from, is skipped and reported.
	FillDirectoryGaps(ctx context.Context, projectID uuid.UUID, people, groups []string) (entities.DirectoryGapImport, error)

	// StrandedTasks lists the project's open tasks that nobody can act on:
	// held by somebody who is no longer an account or an active person, or
	// offered only to people and groups with nobody left who can take them.
	// A task names who may do it by name, so leaving, deactivation and a
	// deleted group all leave it waiting for ever unless somebody hands it
	// over; this is how they find out.
	StrandedTasks(ctx context.Context, projectID uuid.UUID) ([]entities.StrandedTask, error)

	// HeldTasks lists the project's open tasks one of its people holds: what
	// deactivating them has to decide about.
	HeldTasks(ctx context.Context, projectID, participantID uuid.UUID) ([]entities.HeldTask, error)

	// SetParticipantActive deactivates or reactivates one of the project's
	// people. Deactivating does with the open tasks they hold what work says:
	// keep them, put them back on offer, or hand them to one account, each as
	// a hand-over by actor with work's reason. The result names every task
	// still with them.
	SetParticipantActive(ctx context.Context, projectID, participantID uuid.UUID, active bool, work entities.HeldWork, actor string) (entities.ActivationResult, error)

	// PeopleUsage lists the project's people, each with what still needs
	// them: open tasks they hold, are offered or delegated; live process
	// models and decision tables that name them; other people whose person
	// field names them; and unfinished runs they started. A person with none
	// can be cleaned up.
	PeopleUsage(ctx context.Context, projectID uuid.UUID) ([]entities.PersonUsage, error)

	// CleanUpPeople takes out of the project's People the ones named that
	// nothing still needs, read again at the time. Anybody needed, or whose
	// removal is refused, is kept and the result says why.
	CleanUpPeople(ctx context.Context, projectID uuid.UUID, ids []uuid.UUID, actor string) (entities.PeopleCleanUp, error)

	// ParticipantTeams names the teams one of the project's people is in now.
	ParticipantTeams(ctx context.Context, projectID, participantID uuid.UUID) ([]string, error)

	// MoveTeamWork does what work says with the open tasks the person holds
	// that were offered to one of the teams left. Their other tasks stay.
	MoveTeamWork(ctx context.Context, projectID, participantID uuid.UUID, left []string, work entities.HeldWork, actor string) (entities.TeamWorkResult, error)
}
