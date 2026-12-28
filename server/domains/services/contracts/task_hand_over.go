package contracts

// MaxHandOverReasonLength is the longest reason a hand-over may carry, in
// characters. The reason is kept in the audit trail for as long as the trail
// is, so what somebody may put there is bounded.
const MaxHandOverReasonLength = 1000

// HandOver says who is moving a task, to whom, and why.
type HandOver struct {
	// Actor is the signed-in caller making the change. An endpoint takes it
	// from the verified token, never from the request body.
	Actor string
	// Target is who receives the task. Empty for a release and a hand-back,
	// which name nobody.
	Target string
	// Reason is why. Required unless Actor holds the task: somebody handing
	// on their own work need not explain it, and an administrator overriding
	// whose work it is must.
	Reason string
}

// MaxForwardTargets bounds how many people and units one forward names
// together: a task offered to more is a broadcast, which a unit says better.
const MaxForwardTargets = 50

// Forward says who is forwarding a task, to which people and units, and why.
// The task is offered to them in place of whoever it was held by or offered
// to, and the first of them to claim it holds it.
type Forward struct {
	// Actor is the signed-in caller, from the verified token.
	Actor string
	// People are usernames: accounts of the organization, or active people
	// of the task's project.
	People []string
	// Units are the names of groups that have somebody who can take work.
	Units []string
	// Reason is why. Always required: a forward changes who the process
	// offered the task to.
	Reason string
}
