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

	"github.com/gsoultan/metis/server/domains/entities"
)

const (
	// MaxConditions is how many conditions one rule may hold.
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
	entities.MatchSameAsStarter, entities.MatchSameAsPerson,
	entities.MatchIsYes, entities.MatchIsNo,
}

// Validate checks a rule against the project's fields. It is what a deploy
// asks, so a process naming a field the project does not have, or a grade
// that is not one of the grades, is refused before any run reaches it.
func Validate(rule entities.PeopleMatch, fields []entities.PersonField) error {
	if len(rule.Where) == 0 {
		return fmt.Errorf("people who match needs at least one condition")
	}
	if len(rule.Where) > MaxConditions {
		return fmt.Errorf("people who match holds at most %d conditions", MaxConditions)
	}
	switch rule.StarterDetails {
	case "", entities.StarterAtStart, entities.StarterNow:
	default:
		return fmt.Errorf("the starter's details are read %q or %q, not %q", entities.StarterAtStart, entities.StarterNow, rule.StarterDetails)
	}
	if strings.ContainsFunc(rule.FallbackGroup, isControl) || len(rule.FallbackGroup) > maxValueLength {
		return fmt.Errorf("the fallback team's name is not usable")
	}
	byKey := fieldsByKey(fields)
	for i, condition := range rule.Where {
		if err := validateCondition(condition, byKey); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
	}
	return nil
}

func validateCondition(c entities.MatchCondition, byKey map[string]entities.PersonField) error {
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
	switch c.Op {
	case entities.MatchIs:
		_, err := fixedValue(field, kind, c.Value)
		return err
	case entities.MatchOneOf:
		if len(c.Values) == 0 || len(c.Values) > MaxValues {
			return fmt.Errorf("one of needs 1 to %d values", MaxValues)
		}
		for _, value := range c.Values {
			if _, err := fixedValue(field, kind, value); err != nil {
				return err
			}
		}
		return nil
	case entities.MatchAtLeast:
		if kind != entities.PersonFieldChoice {
			return fmt.Errorf("at or above needs a choice field; %q is %s", c.Field, kind)
		}
		_, err := fixedValue(field, kind, c.Value)
		return err
	case entities.MatchSameAsStarter:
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
	default: // is_yes, is_no
		if kind != entities.PersonFieldYesNo {
			return fmt.Errorf("is yes and is no need a yes/no field; %q is %s", c.Field, kind)
		}
		return nil
	}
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
	for _, c := range rule.Where {
		add(c.Field)
		add(c.StarterField)
	}
	return out
}

func fieldsByKey(fields []entities.PersonField) map[string]entities.PersonField {
	out := make(map[string]entities.PersonField, len(fields))
	for _, field := range fields {
		out[field.Key] = field
	}
	return out
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
