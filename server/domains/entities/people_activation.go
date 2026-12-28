package entities

import (
	"time"

	"github.com/google/uuid"
)

// What deactivating somebody does with the open tasks they hold.
const (
	// HeldWorkKeep leaves them with the person. Nobody can act on them until
	// somebody hands them over; they are listed as stranded until then.
	HeldWorkKeep = "keep"
	// HeldWorkRelease puts them back on offer, unclaimed, to whoever the step
	// offers them to.
	HeldWorkRelease = "release"
	// HeldWorkHandOver gives them to one named account.
	HeldWorkHandOver = "hand_over"
	// HeldWorkOfferAgain offers each to whoever its step's rule finds now,
	// for a step that names its people by a rule; any other is released.
	HeldWorkOfferAgain = "offer_again"
	// HeldWorkForward offers each to the people and units named, any of whom
	// may then claim it.
	HeldWorkForward = "forward"
)

// HeldWork is what to do with the open tasks a person holds when they are
// deactivated.
type HeldWork struct {
	// Do is one of the HeldWork* constants. Empty means HeldWorkKeep.
	Do string `json:"do,omitzero"`
	// To is the account the tasks go to, for HeldWorkHandOver.
	To string `json:"to,omitzero"`
	// People and Units are who the tasks are offered to, for HeldWorkForward.
	People []string `json:"people,omitzero"`
	Units  []string `json:"units,omitzero"`
	// Reason is why, kept on each task's history. Required to move a task:
	// whoever deactivates somebody does not hold their work.
	Reason string `json:"reason,omitzero"`
}

// HeldTask is one open task a person holds, or one only they could take.
type HeldTask struct {
	TaskID     uuid.UUID `json:"task_id"`
	Name       string    `json:"name"`
	InstanceID uuid.UUID `json:"instance_id,omitzero"`
	Since      time.Time `json:"since,omitzero"`
	// OfferedOnly says nobody holds the task: it is offered to the person,
	// and to nobody else who can still take it. Deactivating them would leave
	// it waiting for ever, so it is moved with the work they hold. Releasing
	// such a task changes nothing; it needs a hand-over or an offer again.
	OfferedOnly bool `json:"offered_only,omitzero"`
}

// ActivationResult is what changing whether somebody is active did.
type ActivationResult struct {
	Participant WorkflowUser `json:"participant"`
	// Moved counts the held tasks handed over or released.
	Moved int `json:"moved"`
	// Kept are the held tasks still with the person: all of them when the
	// work was kept, and any a move was refused for, with why.
	Kept []KeptTask `json:"kept,omitzero"`
}

// TeamWorkResult is what was done with the tasks a person held through the
// teams they left.
type TeamWorkResult struct {
	// Moved counts the tasks moved.
	Moved int `json:"moved"`
	// Kept are the ones still with the person, with why a move was refused.
	Kept []KeptTask `json:"kept,omitzero"`
}

// KeptTask is a held task that stayed with a deactivated person.
type KeptTask struct {
	HeldTask
	// Why it was not moved, when a move was asked for and refused.
	Why string `json:"why,omitzero"`
}
