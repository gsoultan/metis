package entities

// StepCandidates is who a step of a running instance would be offered to if
// the run reached it now. Nothing is offered: the step's task is made, and
// its people chosen, only when the run gets there, from the facts as they
// are then.
type StepCandidates struct {
	Step string `json:"step"`
	Name string `json:"name,omitzero"`
	// Match is the people-match outcome, for a step offered to people who
	// match a rule.
	Match *MatchOutcome `json:"match,omitzero"`
	// Assignee, CandidateUsers and CandidateGroups are the step's own names,
	// a lone variable such as ${approver} read from the run, for a step
	// that names people directly.
	Assignee        string   `json:"assignee,omitzero"`
	CandidateUsers  []string `json:"candidate_users,omitzero"`
	CandidateGroups []string `json:"candidate_groups,omitzero"`
	// DecidedBy names the decision table that picks the step's people when
	// its task is made. It is not run here: a table can read what the steps
	// before it have yet to write.
	DecidedBy string `json:"decided_by,omitzero"`
}
