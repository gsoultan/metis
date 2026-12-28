package contracts

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// TaskHandOverService moves a task between people. Every method names who is
// asking and may carry why; each decides, holding the task's row, whether that
// person may, and refuses with a reason a person can act on.
type TaskHandOverService interface {
	// AssignTask gives the task to change.Target, who holds it from then on.
	AssignTask(ctx context.Context, id uuid.UUID, change HandOver) error
	// DelegateTask hands the task to change.Target to work on.
	DelegateTask(ctx context.Context, id uuid.UUID, change HandOver) error
	// ResolveTask hands a delegated task back to its owner, who completes it.
	ResolveTask(ctx context.Context, id uuid.UUID, change HandOver) error
	// UnclaimTask puts a claimed task back for its candidates to claim.
	UnclaimTask(ctx context.Context, id uuid.UUID, change HandOver) error
	// RematchTask reads the rule of an open task's step again and offers
	// the task to whoever it finds now, releasing any claim.
	RematchTask(ctx context.Context, id uuid.UUID, change HandOver) (entities.MatchOutcome, error)
	// ForwardTask offers the task to the people and units forward names, in
	// place of whoever held it or was offered it. Administrators only.
	ForwardTask(ctx context.Context, id uuid.UUID, forward Forward) error
	// UpdateTask changes the fields of the task that edit carries, and no
	// others.
	UpdateTask(ctx context.Context, id uuid.UUID, edit TaskEdit) error
}
