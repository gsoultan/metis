package entities

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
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
	// MatchAbove and MatchBelow: a number is more, or less, than Value.
	MatchAbove = "above"
	MatchBelow = "below"
	// MatchBetween: a number is from Value to To, both included.
	MatchBetween = "between"
	// MatchFromVariable: the field holds what the run's variable Variable
	// holds, such as the department a decision table chose.
	MatchFromVariable = "from_variable"
)

// The tests a condition may make of the groups a person is in. Field names
// what is tested, MatchGroup or MatchGroupRole, in place of a person field:
// groups are the organization's, not a field of the person.
//
// Group tests read the groups as they are when the task is made, as a
// starter read StarterNow is read.
const (
	// MatchGroup is the Field of a test of which groups a person is in.
	MatchGroup = "group"
	// MatchGroupRole is the Field of a test of what a person is in a group.
	MatchGroupRole = "group_role"

	// MatchInGroup: the person is in the group named Value itself.
	MatchInGroup = "in"
	// MatchInOrInside: the person is in the group named Value, or in a group
	// inside it at any depth: everyone in Finance and in its teams.
	MatchInOrInside = "in_or_inside"
	// MatchHeadOf: the person is a head of the group named Value. A group
	// with no head this project can give work to is answered by the heads of
	// the group it sits in, and so on up.
	MatchHeadOf = "head_of"
	// MatchHeadOfStarters: the person is a head of the starter's group: their
	// main group, or with Value a kind such as Division, the nearest group of
	// that kind at or above it. Heads are looked for upwards as MatchHeadOf
	// does, and a head who started the run is passed over for the head above
	// unless the match includes the starter.
	MatchHeadOfStarters = "head_of_starters"
)

// IsGroupTest reports whether a condition tests a person's groups rather
// than one of their fields.
func (c MatchCondition) IsGroupTest() bool {
	switch c.Op {
	case MatchInGroup, MatchInOrInside, MatchHeadOf, MatchHeadOfStarters:
		return true
	}
	return false
}

// GroupNode is one group of an organization as a rule reads it: where it
// sits and what kind it is.
type GroupNode struct {
	ID       uuid.UUID
	Name     string
	Kind     string
	ParentID *uuid.UUID
	// Nameable says the project the rule runs in can name the group: one
	// made in it, or one made for the whole organization. A group made in
	// another project still nests, but a rule cannot name it.
	Nameable bool
}

// GroupMembership is one person's place in one group.
type GroupMembership struct {
	GroupID  uuid.UUID
	PersonID uuid.UUID
	Head     bool
	Main     bool
}

// How a rule with several rules in it picks who is offered the task.
const (
	// PickFirst offers the task to whoever the first rule that finds anybody
	// finds. Rules are tried in order, so a specific rule placed above a
	// general one wins. The default.
	PickFirst = "first"
	// PickAll offers the task to everyone any rule finds.
	PickAll = "all"
)

// MatchUsername is the field name a condition uses for a person's username,
// which is not one of their person fields: "the starter's manager" is
// username same_as_starter reports_to.
const MatchUsername = "username"

// The details every person has without a project defining a field for them:
// read from their positions and roles, not from their person fields. A
// project that defined a field with one of these keys before they were built
// in keeps its own field under that key.
const (
	// MatchTitle is a person's title: a test of it holds when the title of
	// any position they hold now passes.
	MatchTitle = "title"
	// MatchReportsTo is who a person reports to in their main position, by
	// username: "the starter's manager" is username same_as_starter
	// reports_to.
	MatchReportsTo = "reports_to"
	// MatchRoles is the roles a person holds: a test of it holds when any of
	// their roles passes.
	MatchRoles = "roles"
)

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
	// Where is a rule of one condition list. A process written before rules
	// could be listed names its people this way; it reads as Rules holding
	// one rule. Rules wins when both are set.
	Where []MatchCondition `json:"where,omitzero"`
	// Rules are tried in order. See Pick.
	Rules []MatchRule `json:"rules,omitzero"`
	// Pick is PickFirst (the default when empty) or PickAll.
	Pick string `json:"pick,omitzero"`
	// Team, when set, offers the task only to members of that team, however
	// many people a rule finds outside it.
	Team string `json:"team,omitzero"`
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
	// EscalateAfter is how long a task offered by one rule may wait
	// unclaimed before it is offered by the next rule that finds somebody,
	// as an ISO 8601 duration such as PT8H. Empty, it waits. Only with
	// PickFirst and more than one rule.
	EscalateAfter string `json:"escalate_after,omitzero"`
	// SkipAway leaves out people marked away for the moment the task is
	// made. A rule that finds only people who are away finds nobody, and the
	// next rule is tried.
	SkipAway bool `json:"skip_away,omitzero"`
}

// MatchRule is one rule of a people match: when the request is like this,
// offer the task to people like that.
type MatchRule struct {
	// Name says what the rule is for, such as "HR at the starter's branch".
	// It is shown on the task that the rule chose people for.
	Name string `json:"name,omitzero"`
	// When holds the conditions on the request the rule is for. Empty, the
	// rule is for every request.
	When []RequestCondition `json:"when,omitzero"`
	// Where holds the conditions a person must meet. Empty only in a rule
	// of a match scoped to a team: then it is everyone in the team.
	Where []MatchCondition `json:"where,omitzero"`
}

// MatchCondition is one test of a person's field.
type MatchCondition struct {
	Field        string   `json:"field"`
	Op           string   `json:"op"`
	Value        string   `json:"value,omitzero"`
	Values       []string `json:"values,omitzero"`
	StarterField string   `json:"starter_field,omitzero"`
	Variable     string   `json:"variable,omitzero"`
	// To is the upper end of between, with Value the lower.
	To string `json:"to,omitzero"`
	// Levels, with same_as_starter on a person field such as reports_to,
	// follows that field up so many times: 2 is the starter's manager's
	// manager. Zero and one are the starter's own value.
	Levels int `json:"levels,omitzero"`
}

// RequestCondition is one test of the request a task is made for: a
// variable of the run, such as the amount asked for, or a detail of the
// person who started it, such as their grade. Exactly one of Variable and
// Starter names what is tested.
type RequestCondition struct {
	Variable string `json:"variable,omitzero"`
	// Starter is the key of a person field of the starter, or "username".
	Starter string   `json:"starter,omitzero"`
	Op      string   `json:"op"`
	Value   string   `json:"value,omitzero"`
	Values  []string `json:"values,omitzero"`
	To      string   `json:"to,omitzero"`
}

// RuleList is the match's rules in order: Rules, or Where as the one rule.
func (m PeopleMatch) RuleList() []MatchRule {
	if len(m.Rules) > 0 {
		return m.Rules
	}
	if len(m.Where) > 0 {
		return []MatchRule{{Where: m.Where}}
	}
	return nil
}

// PicksAll reports whether the task goes to everyone any rule finds.
func (m PeopleMatch) PicksAll() bool { return m.Pick == PickAll }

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
	// AfterRule skips the rules up to and including that number, counted
	// from 1: the next rule is tried when a task waited too long.
	AfterRule int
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
	// RuleNumber is the rule that chose the people, counted from 1. Zero
	// when nobody matched, or when the match offers to everyone any rule
	// finds.
	RuleNumber int `json:"rule_number,omitzero"`
	// RuleName is that rule's name, when it has one.
	RuleName string `json:"rule_name,omitzero"`
	// Tried says, for each rule tried before the one that chose, why it
	// chose nobody.
	Tried []RuleTried `json:"tried,omitzero"`
}

// RuleTried is a rule that offered the task to nobody, and why.
type RuleTried struct {
	Number int    `json:"number"`
	Name   string `json:"name,omitzero"`
	Why    string `json:"why"`
}
