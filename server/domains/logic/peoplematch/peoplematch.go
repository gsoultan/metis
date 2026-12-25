// Package peoplematch holds the rules for offering a task to "people who
// match": which rules a process may name, and who a rule admits once the
// starter's details are known.
//
// It reads nothing itself. The caller hands it the project's fields, the
// starter and the people a lookup found, so the same rule reads the same way
// when a process is deployed, when a task is made and in a test.
package peoplematch

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
)

const (
	// MaxRules is how many rules one match may list.
	MaxRules = 20
	// MaxConditions is how many conditions one rule may hold, on the person
	// and on the request each.
	MaxConditions = 10
	// MaxValues is how many values a one_of condition may list.
	MaxValues = 50
	// MaxMatches is the most people a rule may offer a task to. A rule that
	// finds more is almost always missing a condition, and offering an
	// approval to a whole company is not a routing decision.
	MaxMatches = 200
	// maxValueLength bounds a fixed value, as a person's value is bounded.
	maxValueLength = 255
)

var variablePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

var ops = []string{
	entities.MatchIs, entities.MatchOneOf, entities.MatchAtLeast,
	entities.MatchSameAsStarter, entities.MatchSameAsPerson, entities.MatchFromVariable,
	entities.MatchIsYes, entities.MatchIsNo,
	entities.MatchAbove, entities.MatchBelow, entities.MatchBetween,
	entities.MatchInGroup, entities.MatchInOrInside, entities.MatchHeadOf, entities.MatchHeadOfStarters,
}

var requestOps = []string{
	entities.MatchIs, entities.MatchOneOf, entities.MatchAtLeast,
	entities.MatchIsYes, entities.MatchIsNo,
	entities.MatchAbove, entities.MatchBelow, entities.MatchBetween,
}

// MaxLevels is how far up a chain such as reports_to a condition may go.
const MaxLevels = 10

// Validate checks a match against the project's fields. It is what a deploy
// asks, so a process naming a field the project does not have, or a grade
// that is not one of the grades, is refused before any run reaches it.
func Validate(match entities.PeopleMatch, fields []entities.PersonField) error {
	rules := match.RuleList()
	if len(rules) == 0 {
		return fmt.Errorf("people who match needs at least one rule with a condition")
	}
	if len(rules) > MaxRules {
		return fmt.Errorf("people who match holds at most %d rules", MaxRules)
	}
	switch match.Pick {
	case "", entities.PickFirst, entities.PickAll:
	default:
		return fmt.Errorf("people who match picks %q or %q, not %q", entities.PickFirst, entities.PickAll, match.Pick)
	}
	switch match.StarterDetails {
	case "", entities.StarterAtStart, entities.StarterNow:
	default:
		return fmt.Errorf("the starter's details are read %q or %q, not %q", entities.StarterAtStart, entities.StarterNow, match.StarterDetails)
	}
	if !usableName(match.FallbackGroup) {
		return fmt.Errorf("the fallback team's name is not usable")
	}
	if !usableName(match.Team) {
		return fmt.Errorf("the team's name is not usable")
	}
	if err := validateEscalation(match, len(rules)); err != nil {
		return err
	}
	byKey := fieldsByKey(fields)
	for i, rule := range rules {
		if err := validateRule(rule, strings.TrimSpace(match.Team) != "", byKey); err != nil {
			if len(rules) == 1 {
				return err
			}
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return nil
}

// Bounds on how long a task may wait before the next rule is tried: shorter
// than a minute is a loop, longer than a year is a mistake.
const (
	minEscalation = time.Minute
	maxEscalation = 366 * 24 * time.Hour
)

// EscalationDue says when a task offered at offeredAt is offered by the next
// rule, for an escalate_after that Validate accepted.
func EscalationDue(expr string, offeredAt time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(expr)
	if !strings.HasPrefix(strings.ToUpper(trimmed), "P") {
		return time.Time{}, fmt.Errorf("escalate_after is a duration such as PT8H or P1D, not %q", expr)
	}
	due, err := entities.ParseTimerExpression(trimmed, offeredAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("escalate_after is a duration such as PT8H or P1D: %w", err)
	}
	return due, nil
}

func validateEscalation(match entities.PeopleMatch, rules int) error {
	if strings.TrimSpace(match.EscalateAfter) == "" {
		return nil
	}
	if match.PicksAll() {
		return fmt.Errorf("escalate_after moves a task to the next rule, so it needs pick %q", entities.PickFirst)
	}
	if rules < 2 {
		return fmt.Errorf("escalate_after moves a task to the next rule, so it needs at least two rules")
	}
	now := time.Now()
	due, err := EscalationDue(match.EscalateAfter, now)
	if err != nil {
		return err
	}
	if wait := due.Sub(now); wait < minEscalation || wait > maxEscalation {
		return fmt.Errorf("escalate_after is between one minute and a year, not %q", match.EscalateAfter)
	}
	return nil
}

func validateRule(rule entities.MatchRule, scoped bool, byKey map[string]entities.PersonField) error {
	if !usableName(rule.Name) {
		return fmt.Errorf("the rule's name is not usable")
	}
	if len(rule.Where) == 0 && !scoped {
		return fmt.Errorf("people who match needs at least one condition on the person, or a team to offer the task to")
	}
	if len(rule.Where) > MaxConditions || len(rule.When) > MaxConditions {
		return fmt.Errorf("a rule holds at most %d conditions on the person and %d on the request", MaxConditions, MaxConditions)
	}
	for i, condition := range rule.When {
		if err := validateRequest(condition, byKey); err != nil {
			return fmt.Errorf("request condition %d: %w", i+1, err)
		}
	}
	for i, condition := range rule.Where {
		if err := validateCondition(condition, byKey); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
	}
	return nil
}

func validateCondition(c entities.MatchCondition, byKey map[string]entities.PersonField) error {
	if c.IsGroupTest() {
		return validateGroupTest(c)
	}
	if !slices.Contains(ops, c.Op) {
		return fmt.Errorf("%q is not a test; use %s", c.Op, strings.Join(ops, ", "))
	}
	field, isField := byKey[c.Field]
	if c.Field != entities.MatchUsername && !isField {
		return fmt.Errorf("this project has no person field %q", c.Field)
	}
	kind := field.Kind
	if c.Field == entities.MatchUsername {
		kind = entities.PersonFieldPerson
	}
	if c.Levels != 0 && (c.Op != entities.MatchSameAsStarter || c.Levels < 1 || c.Levels > MaxLevels) {
		return fmt.Errorf("levels go up a chain such as reports_to with same_as_starter, from 1 to %d", MaxLevels)
	}
	switch c.Op {
	case entities.MatchSameAsStarter:
		key := c.StarterField
		if key == "" {
			key = c.Field
		}
		if c.Levels > 1 && byKey[key].Kind != entities.PersonFieldPerson {
			return fmt.Errorf("levels go up a field that names a person, such as reports_to; %q does not", key)
		}
		if c.StarterField == "" || c.StarterField == c.Field {
			return nil
		}
		if _, ok := byKey[c.StarterField]; !ok && c.StarterField != entities.MatchUsername {
			return fmt.Errorf("this project has no person field %q to read from the starter", c.StarterField)
		}
		return nil
	case entities.MatchSameAsPerson:
		if !variablePattern.MatchString(c.Variable) {
			return fmt.Errorf("same as a person needs the name of the variable holding their username")
		}
		return nil
	case entities.MatchFromVariable:
		if !variablePattern.MatchString(c.Variable) {
			return fmt.Errorf("the value of a variable needs the variable's name")
		}
		return nil
	}
	return validateTest(field, kind, c.Field, c.Op, c.Value, c.Values, c.To)
}

// validateRequest checks a condition on the request: a variable of the run,
// or a detail of the starter.
func validateRequest(c entities.RequestCondition, byKey map[string]entities.PersonField) error {
	if !slices.Contains(requestOps, c.Op) {
		return fmt.Errorf("%q is not a test of the request; use %s", c.Op, strings.Join(requestOps, ", "))
	}
	switch {
	case c.Variable != "" && c.Starter != "":
		return fmt.Errorf("a request condition tests a variable or a detail of the starter, not both")
	case c.Variable != "":
		if !variablePattern.MatchString(c.Variable) {
			return fmt.Errorf("%q is not a variable's name", c.Variable)
		}
		// A variable has no declared kind here: it is whatever the form or
		// a step wrote. Its tests are checked as text, numbers or yes/no.
		kind := entities.PersonFieldText
		switch c.Op {
		case entities.MatchAbove, entities.MatchBelow, entities.MatchBetween:
			kind = entities.PersonFieldNumber
		case entities.MatchAtLeast:
			return fmt.Errorf("at or above needs a choice field of the starter; a variable has no order of options")
		case entities.MatchIsYes, entities.MatchIsNo:
			return nil
		}
		return validateTest(entities.PersonField{Label: c.Variable}, kind, c.Variable, c.Op, c.Value, c.Values, c.To)
	case c.Starter != "":
		field, isField := byKey[c.Starter]
		if c.Starter != entities.MatchUsername && !isField {
			return fmt.Errorf("this project has no person field %q to read from the starter", c.Starter)
		}
		kind := field.Kind
		if c.Starter == entities.MatchUsername {
			kind = entities.PersonFieldPerson
		}
		return validateTest(field, kind, c.Starter, c.Op, c.Value, c.Values, c.To)
	}
	return fmt.Errorf("a request condition needs a variable or a detail of the starter to test")
}

// validateTest checks a test that compares with fixed values.
func validateTest(field entities.PersonField, kind, name, op, value string, values []string, to string) error {
	switch op {
	case entities.MatchIs:
		_, err := fixedValue(field, kind, value)
		return err
	case entities.MatchOneOf:
		if len(values) == 0 || len(values) > MaxValues {
			return fmt.Errorf("one of needs 1 to %d values", MaxValues)
		}
		for _, v := range values {
			if _, err := fixedValue(field, kind, v); err != nil {
				return err
			}
		}
		return nil
	case entities.MatchAtLeast:
		if kind != entities.PersonFieldChoice {
			return fmt.Errorf("at or above needs a choice field; %q is %s", name, kind)
		}
		_, err := fixedValue(field, kind, value)
		return err
	case entities.MatchAbove, entities.MatchBelow, entities.MatchBetween:
		if kind != entities.PersonFieldNumber {
			return fmt.Errorf("above, below and between need a number field; %q is %s", name, kind)
		}
		_, _, err := numberRange(op, value, to)
		return err
	case entities.MatchIsYes, entities.MatchIsNo:
		if kind != entities.PersonFieldYesNo {
			return fmt.Errorf("is yes and is no need a yes/no field; %q is %s", name, kind)
		}
		return nil
	}
	return fmt.Errorf("%q is not a test", op)
}

// numberRange is the range a number test admits. A nil end is open.
func numberRange(op, value, to string) (low, high *float64, err error) {
	from, ok := personfields.ParseNumber(value)
	if !ok {
		return nil, nil, fmt.Errorf("%q is not a number", value)
	}
	switch op {
	case entities.MatchAbove:
		return &from, nil, nil
	case entities.MatchBelow:
		return nil, &from, nil
	}
	upTo, ok := personfields.ParseNumber(to)
	if !ok {
		return nil, nil, fmt.Errorf("between needs a number to end at; %q is not one", to)
	}
	if upTo < from {
		return nil, nil, fmt.Errorf("between %s and %s ends below where it starts", value, to)
	}
	return &from, &upTo, nil
}

func usableName(name string) bool {
	return !strings.ContainsFunc(name, isControl) && len(name) <= maxValueLength
}

// fixedValue is a value a rule fixes, as people's values hold it: a choice
// in its option's spelling.
func fixedValue(field entities.PersonField, kind, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("a value is missing")
	}
	if len(value) > maxValueLength || strings.ContainsFunc(value, isControl) {
		return "", fmt.Errorf("the value %q is not usable", value)
	}
	switch kind {
	case entities.PersonFieldChoice:
		for _, option := range field.Options {
			if strings.EqualFold(option, value) {
				return option, nil
			}
		}
		return "", fmt.Errorf("%q is not one of the choices for %s: %s", value, field.Label, strings.Join(field.Options, ", "))
	case entities.PersonFieldYesNo:
		return "", fmt.Errorf("use is yes or is no for %s", field.Label)
	case entities.PersonFieldNumber:
		number, ok := personfields.ParseNumber(value)
		if !ok {
			return "", fmt.Errorf("%s is a number, not %q", field.Label, value)
		}
		return personfields.FormatNumber(number), nil
	}
	return value, nil
}

// FieldsUsed lists the person fields a rule reads, for the check that a
// field still in use is not deleted.
func FieldsUsed(rule entities.PeopleMatch) []string {
	var out []string
	add := func(key string) {
		if key != "" && key != entities.MatchUsername && !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	for _, r := range rule.RuleList() {
		for _, c := range r.Where {
			if c.IsGroupTest() {
				continue
			}
			add(c.Field)
			add(c.StarterField)
		}
		for _, c := range r.When {
			add(c.Starter)
		}
	}
	return out
}

// fieldsByKey is the project's fields by key, with the built-in details the
// project has not defined a field of its own for.
func fieldsByKey(fields []entities.PersonField) map[string]entities.PersonField {
	out := make(map[string]entities.PersonField, len(fields)+len(builtinFields))
	for _, field := range builtinFields {
		out[field.Key] = field
	}
	for _, field := range fields {
		out[field.Key] = field
	}
	return out
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
