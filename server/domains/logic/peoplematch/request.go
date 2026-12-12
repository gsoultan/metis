package peoplematch

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
)

// Applies reports whether a rule is for this request: whether every one of
// its conditions on the request holds. When one does not, why says which,
// in words; described is each condition that held.
//
// A condition on a variable the run does not hold, or a detail the starter
// does not have, does not hold: a rule for "amount above 100M" is not for a
// request that names no amount.
func Applies(rule entities.MatchRule, fields []entities.PersonField, facts Facts) (applies bool, why string, described []string) {
	byKey := fieldsByKey(fields)
	for _, c := range rule.When {
		holds, words := requestHolds(c, byKey, facts)
		if !holds {
			return false, words, described
		}
		described = append(described, words)
	}
	return true, "", described
}

// requestHolds tests one condition on the request, and says it in words:
// what held, or why it did not.
func requestHolds(c entities.RequestCondition, byKey map[string]entities.PersonField, facts Facts) (bool, string) {
	label, field, kind := c.Variable, entities.PersonField{Label: c.Variable}, entities.PersonFieldText
	var held string
	var present bool
	if c.Starter != "" {
		field = byKey[c.Starter]
		kind = field.Kind
		if c.Starter == entities.MatchUsername {
			kind = entities.PersonFieldPerson
		}
		label = "the starter's " + strings.ToLower(labelOf(field, c.Starter))
		if facts.Starter == nil {
			return false, "the run records nobody who started it"
		}
		held = facts.Starter[c.Starter]
		present = held != ""
	} else {
		held, present = TextOf(facts.Variables[c.Variable])
	}
	if !present {
		return false, fmt.Sprintf("%s is not set", label)
	}
	// What the request held is said when a condition fails; a value only
	// some may read is not.
	said := held
	if c.Starter != "" {
		said = shown(field, held)
	}

	switch c.Op {
	case entities.MatchAbove, entities.MatchBelow, entities.MatchBetween:
		low, high, err := numberRange(c.Op, c.Value, c.To)
		if err != nil {
			return false, fmt.Sprintf("%s: %v", label, err)
		}
		number, ok := personfields.ParseNumber(held)
		words := describeNumber(label, c.Op, c.Value, c.To)
		if !ok {
			return false, fmt.Sprintf("%s is %q, not a number", label, said)
		}
		if !inRange(number, low, high, c.Op != entities.MatchBetween) {
			return false, fmt.Sprintf("%s is %s, so not: %s", label, said, words)
		}
		return true, words
	case entities.MatchIsYes, entities.MatchIsNo:
		want := entities.PersonFieldYes
		if c.Op == entities.MatchIsNo {
			want = entities.PersonFieldNo
		}
		words := fmt.Sprintf("%s is %s", label, want)
		if !strings.EqualFold(held, want) && !strings.EqualFold(held, map[string]string{"yes": "true", "no": "false"}[want]) {
			return false, fmt.Sprintf("%s is %s, so not: %s", label, said, words)
		}
		return true, words
	case entities.MatchAtLeast:
		value, err := fixedValue(field, kind, c.Value)
		if err != nil {
			return false, fmt.Sprintf("%s: %v", label, err)
		}
		words := fmt.Sprintf("%s at or above %s", label, value)
		from, at := slices.Index(field.Options, value), slices.Index(field.Options, held)
		if at < 0 || at < from {
			return false, fmt.Sprintf("%s is %s, so not: %s", label, said, words)
		}
		return true, words
	}

	values := []string{c.Value}
	if c.Op == entities.MatchOneOf {
		values = c.Values
	}
	allowed := make([]string, 0, len(values))
	for _, raw := range values {
		value, err := fixedValue(field, kind, raw)
		if err != nil {
			return false, fmt.Sprintf("%s: %v", label, err)
		}
		allowed = append(allowed, value)
	}
	if len(allowed) == 0 {
		return false, fmt.Sprintf("%s: a value is missing", label)
	}
	words := fmt.Sprintf("%s is %s", label, allowed[0])
	if c.Op == entities.MatchOneOf {
		words = fmt.Sprintf("%s is one of %s", label, strings.Join(allowed, ", "))
	}
	if !contains(allowed, held, true) {
		return false, fmt.Sprintf("%s is %s, so not: %s", label, said, words)
	}
	return true, words
}
