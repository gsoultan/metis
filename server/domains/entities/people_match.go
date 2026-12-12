package entities

import (
	"encoding/json"
	"fmt"
)

// PeopleMatchProperty is the node property a user task names the people who
// may do it by: everyone in the project whose person fields satisfy a rule,
// such as "grade at or above Manager, in the starter's department".
const PeopleMatchProperty = "people_match"

// The tests a match condition may make of a person's field.
const (
	// MatchIs: the field holds Value.
	MatchIs = "is"
	// MatchOneOf: the field holds one of Values.
	MatchOneOf = "one_of"
	// MatchAtLeast: a choice field holds Value or an option after it, in the
	// order the field lists its options.
	MatchAtLeast = "at_least"
	// MatchSameAsStarter: the field holds what the starter's StarterField
	// holds (Field when StarterField is empty).
	MatchSameAsStarter = "same_as_starter"
	// MatchSameAsPerson: the field holds what the same field of the person
	// whose username is in Variable holds.
	MatchSameAsPerson = "same_as_person"
	// MatchIsYes and MatchIsNo test a yes/no field.
	MatchIsYes = "is_yes"
	MatchIsNo  = "is_no"
)

// MatchUsername is the field name a condition uses for a person's username,
// which is not one of their person fields: "the starter's manager" is
// username same_as_starter reports_to.
const MatchUsername = "username"

// The two moments the starter's details can be read at.
const (
	// StarterAtStart reads the details the run recorded when it started. A
	// move to another department after that does not move the request.
	StarterAtStart = "at_start"
	// StarterNow reads the starter's details from People when the task is
	// made.
	StarterNow = "now"
)

// PeopleMatch is who may do a step: everyone active in the project whose
// fields satisfy every condition.
//
// The matched usernames become the task's candidates when it is made, so a
// field edited later does not move a task already offered.
type PeopleMatch struct {
	Where []MatchCondition `json:"where"`
	// IncludeStarter lets the starter be one of the matches. Off, the
	// default, because nobody approves their own request.
	IncludeStarter bool `json:"include_starter,omitzero"`
	// ExcludeDeciders leaves out whoever already completed a task on this
	// run, for a chain where each level must be somebody new.
	ExcludeDeciders bool `json:"exclude_deciders,omitzero"`
	// FallbackGroup is the team offered the task when nobody matches. With
	// none, the task names nobody, and falls to the people who run the
	// system, as any task naming nobody does.
	FallbackGroup string `json:"fallback_group,omitzero"`
	// StarterDetails is StarterAtStart (the default when empty) or
	// StarterNow.
	StarterDetails string `json:"starter_details,omitzero"`
}

// MatchCondition is one test of a person's field.
type MatchCondition struct {
	Field        string   `json:"field"`
	Op           string   `json:"op"`
	Value        string   `json:"value,omitzero"`
	Values       []string `json:"values,omitzero"`
	StarterField string   `json:"starter_field,omitzero"`
	Variable     string   `json:"variable,omitzero"`
}

// ReadsNow reports whether the rule reads the starter's details from People
// rather than from what the run recorded.
func (m PeopleMatch) ReadsNow() bool { return m.StarterDetails == StarterNow }

// PeopleMatchOf reads the rule a node names, if it names one.
//
// The property arrives as whatever JSON decoded it into, so it is encoded
// and read again rather than walked by hand. A property that is present but
// cannot be read is an error, never "no rule": a step whose rule is lost
// must not be offered to whoever the diagram happens to name besides.
func PeopleMatchOf(node Node) (PeopleMatch, bool, error) {
	raw, ok := node.Properties[PeopleMatchProperty]
	if !ok || raw == nil {
		return PeopleMatch{}, false, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return PeopleMatch{}, true, fmt.Errorf("step %s: its people match cannot be read: %w", node.ID, err)
	}
	var match PeopleMatch
	if err := json.Unmarshal(encoded, &match); err != nil {
		return PeopleMatch{}, true, fmt.Errorf("step %s: its people match cannot be read: %w", node.ID, err)
	}
	return match, true, nil
}

// MatchRun is what a rule is read against: the run the task is for.
type MatchRun struct {
	// StartedBy is the starter's username, empty when the run records none.
	StartedBy string
	// Starter is the run's starter variable, as recorded at start.
	Starter any
	// Variables are the run's variables.
	Variables map[string]any
	// Deciders are the people who already completed a task on the run.
	Deciders []string
}

// MatchOutcome is who a rule offered a task to, and why.
type MatchOutcome struct {
	// Usernames are the people who matched, alphabetically. Empty when
	// nobody did.
	Usernames []string `json:"usernames,omitzero"`
	// FallbackGroup is the team offered the task instead, when nobody
	// matched and the rule names one.
	FallbackGroup string `json:"fallback_group,omitzero"`
	// Nobody says why nobody matched, when nobody did.
	Nobody string `json:"nobody,omitzero"`
	// Rule is the rule in words, with the values it was read as.
	Rule string `json:"rule,omitzero"`
}
