package peoplematch

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
)

// Facts is what a rule is read against when a task is made.
type Facts struct {
	// Starter is the starter's details by field key, with their username
	// under "username". Nil when the run records no starter.
	Starter map[string]string
	// Variables are the run's variables, for a rule that names a person by
	// the variable holding their username.
	Variables map[string]any
	// Person returns the details of an active person of the project by
	// username, the same shape as Starter.
	Person func(username string) (map[string]string, bool)
}

// Plan is a rule with every relative value filled in: what a person's
// fields must hold to be offered the task.
type Plan struct {
	// Exact holds the fields that must hold one value, for the fields whose
	// values are stored in one spelling (choice, yes/no, person). A lookup
	// can narrow by them before anybody is read.
	Exact map[string]string
	// Username fixes who, when a condition names one person.
	Username string
	// Nobody, when set, says why no person can match, such as a starter with
	// no department. Nobody is then read.
	Nobody string
	// Described is each condition in words, with the values it was read as.
	Described []string
	tests     []test
}

// test is one condition as it is checked against a person.
type test struct {
	field   string
	allowed []string
	// fold compares ignoring case, for a text field, whose values are kept
	// as typed.
	fold bool
	// numeric tests a number field against a range in place of allowed.
	numeric   bool
	low, high *float64
	// open leaves the ends out: above and below are strict.
	open bool
	// builtin reads a built-in detail from the person's positions or roles
	// rather than their fields, and holds when any value they hold passes.
	builtin bool
}

// Resolve reads a rule's conditions on the person against the facts of one
// run.
func Resolve(conditions []entities.MatchCondition, fields []entities.PersonField, facts Facts) Plan {
	byKey := fieldsByKey(fields)
	plan := Plan{Exact: map[string]string{}}
	for _, c := range conditions {
		if c.IsGroupTest() {
			// Read by the caller, which has the groups.
			continue
		}
		field := byKey[c.Field]
		kind := field.Kind
		if c.Field == entities.MatchUsername {
			kind = entities.PersonFieldPerson
		}
		label := labelOf(field, c.Field)
		if isNumberTest(c.Op) {
			low, high, err := numberRange(c.Op, c.Value, c.To)
			if err != nil {
				plan.Nobody = fmt.Sprintf("%s: %v", label, err)
				return plan
			}
			plan.Described = append(plan.Described, describeNumber(label, c.Op, c.Value, c.To))
			plan.tests = append(plan.tests, test{field: c.Field, numeric: true, low: low, high: high, open: c.Op != entities.MatchBetween})
			continue
		}
		allowed, described, nobody := allowedValues(c, field, kind, label, facts, byKey)
		if nobody != "" {
			plan.Nobody = nobody
			return plan
		}
		plan.Described = append(plan.Described, described)
		builtin := isBuiltin(byKey, c.Field)
		plan.tests = append(plan.tests, test{field: c.Field, allowed: allowed, fold: kind == entities.PersonFieldText || kind == "", builtin: builtin})
		// A built-in detail is not in the fields a lookup narrows by, so it is
		// only checked person by person.
		if builtin || len(allowed) != 1 || kind == entities.PersonFieldText || kind == "" {
			continue
		}
		if why := plan.fix(c.Field, label, allowed[0]); why != "" {
			plan.Nobody = why
			return plan
		}
	}
	return plan
}

// fix records that a field must hold value, and says why nobody can match
// when another condition already fixed it to something else.
func (p *Plan) fix(field, label, value string) string {
	if field == entities.MatchUsername {
		if p.Username != "" && p.Username != value {
			return "the conditions name two different people"
		}
		p.Username = value
		return ""
	}
	if held, ok := p.Exact[field]; ok && held != value {
		return fmt.Sprintf("the conditions ask for %s to be both %s and %s", label, held, value)
	}
	p.Exact[field] = value
	return ""
}

func allowedValues(c entities.MatchCondition, field entities.PersonField, kind, label string, facts Facts, byKey map[string]entities.PersonField) (allowed []string, described, nobody string) {
	switch c.Op {
	case entities.MatchIs:
		value, err := fixedValue(field, kind, c.Value)
		if err != nil {
			return nil, "", fmt.Sprintf("%s: %v", label, err)
		}
		return []string{value}, fmt.Sprintf("%s is %s", label, value), ""
	case entities.MatchOneOf:
		for _, raw := range c.Values {
			value, err := fixedValue(field, kind, raw)
			if err != nil {
				return nil, "", fmt.Sprintf("%s: %v", label, err)
			}
			allowed = append(allowed, value)
		}
		return allowed, fmt.Sprintf("%s is one of %s", label, strings.Join(allowed, ", ")), ""
	case entities.MatchAtLeast:
		value, err := fixedValue(field, kind, c.Value)
		if err != nil {
			return nil, "", fmt.Sprintf("%s: %v", label, err)
		}
		from := slices.Index(field.Options, value)
		return slices.Clone(field.Options[from:]), fmt.Sprintf("%s at or above %s", label, value), ""
	case entities.MatchSameAsStarter:
		if facts.Starter == nil {
			return nil, "", "the run records nobody who started it"
		}
		key := c.StarterField
		if key == "" {
			key = c.Field
		}
		value := facts.Starter[key]
		if value == "" {
			return nil, "", fmt.Sprintf("the starter has no %s", key)
		}
		if c.Levels > 1 {
			return upTheChain(label, key, value, c.Levels, facts, byKey)
		}
		return []string{value}, fmt.Sprintf("%s is the starter's %s (%s)", label, key, shown(byKey[key], value)), ""
	case entities.MatchSameAsPerson:
		username, isText := facts.Variables[c.Variable].(string)
		username = strings.TrimSpace(username)
		if !isText || username == "" || facts.Person == nil {
			return nil, "", fmt.Sprintf("the variable %s names nobody", c.Variable)
		}
		person, ok := facts.Person(username)
		if !ok {
			return nil, "", fmt.Sprintf("%s, named by %s, is not an active person of this project", username, c.Variable)
		}
		value := person[c.Field]
		if value == "" {
			return nil, "", fmt.Sprintf("%s has no %s", username, label)
		}
		return []string{value}, fmt.Sprintf("%s is %s's (%s)", label, username, shown(field, value)), ""
	case entities.MatchFromVariable:
		raw, ok := TextOf(facts.Variables[c.Variable])
		if !ok {
			return nil, "", fmt.Sprintf("the variable %s holds no value for %s", c.Variable, label)
		}
		value, err := fixedValue(field, kind, raw)
		if err != nil {
			return nil, "", fmt.Sprintf("%s, from %s: %v", label, c.Variable, err)
		}
		return []string{value}, fmt.Sprintf("%s is %s (from %s)", label, shown(field, value), c.Variable), ""
	case entities.MatchIsYes:
		return []string{entities.PersonFieldYes}, label + " is yes", ""
	case entities.MatchIsNo:
		return []string{entities.PersonFieldNo}, label + " is no", ""
	}
	return nil, "", fmt.Sprintf("%q is not a test", c.Op)
}

// Admits reports whether a person satisfies every condition of the plan.
//
// A lookup narrowed by Exact already; every condition is checked again here,
// so what is offered never rests on the lookup alone.
func (p Plan) Admits(person entities.WorkflowUser) bool {
	if p.Nobody != "" || !person.Active {
		return false
	}
	for _, t := range p.tests {
		if t.builtin {
			if !slices.ContainsFunc(builtinValues(person, t.field), t.holds) {
				return false
			}
			continue
		}
		held := person.Fields[t.field]
		if t.field == entities.MatchUsername {
			held = person.Username
		}
		if held == "" || !t.holds(held) {
			return false
		}
	}
	return true
}

func (t test) holds(held string) bool {
	if !t.numeric {
		return contains(t.allowed, held, t.fold)
	}
	number, ok := personfields.ParseNumber(held)
	return ok && inRange(number, t.low, t.high, t.open)
}

func inRange(number float64, low, high *float64, open bool) bool {
	if low != nil && (number < *low || (open && number == *low)) {
		return false
	}
	if high != nil && (number > *high || (open && number == *high)) {
		return false
	}
	return true
}

func isNumberTest(op string) bool {
	return op == entities.MatchAbove || op == entities.MatchBelow || op == entities.MatchBetween
}

func describeNumber(label, op, value, to string) string {
	switch op {
	case entities.MatchAbove:
		return fmt.Sprintf("%s is above %s", label, value)
	case entities.MatchBelow:
		return fmt.Sprintf("%s is below %s", label, value)
	}
	return fmt.Sprintf("%s is between %s and %s", label, value, to)
}

// TextOf is a variable's value as a rule compares it: text as written, a
// number in the one spelling numbers are kept in, yes or no for a boolean.
// Missing, empty or anything else holds no value.
func TextOf(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		v = strings.TrimSpace(v)
		return v, v != ""
	case bool:
		if v {
			return entities.PersonFieldYes, true
		}
		return entities.PersonFieldNo, true
	}
	if number, ok := numberOf(value); ok {
		return personfields.FormatNumber(number), true
	}
	return "", false
}

func numberOf(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		return personfields.ParseNumber(v.String())
	case string:
		return personfields.ParseNumber(v)
	}
	return 0, false
}

func contains(allowed []string, value string, fold bool) bool {
	for _, a := range allowed {
		if a == value || (fold && strings.EqualFold(a, value)) {
			return true
		}
	}
	return false
}

// StarterFacts reads the run's starter variable into the shape a rule reads:
// each field's value and the username. Anything else the variable holds,
// such as the list of teams, is left out.
func StarterFacts(variable any) map[string]string {
	held, ok := variable.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(held))
	for key, value := range held {
		if text, ok := value.(string); ok {
			out[key] = text
		}
	}
	if out[entities.MatchUsername] == "" {
		return nil
	}
	return out
}

// PersonFacts is a person's details in the shape a rule reads: their fields,
// their username, and the title and manager of their main position where the
// project has no field of its own under those keys.
func PersonFacts(person entities.WorkflowUser, fields []entities.PersonField) map[string]string {
	out := make(map[string]string, len(person.Fields)+3)
	for key, value := range person.Fields {
		out[key] = value
	}
	out[entities.MatchUsername] = person.Username
	return withBuiltins(out, person, fields)
}

// StarterFields is the fields a run records of its starter: their person
// fields and the title and manager of their main position where the project
// has no field of its own under those keys.
func StarterFields(person entities.WorkflowUser, fields []entities.PersonField) map[string]string {
	out := make(map[string]string, len(person.Fields)+2)
	for key, value := range person.Fields {
		out[key] = value
	}
	return withBuiltins(out, person, fields)
}

// hiddenValue stands in the words of a match for a value only some may read.
const hiddenValue = "hidden"

// shown is a person's value as the words of a match may say it.
func shown(field entities.PersonField, value string) string {
	if field.Visibility.Restricted() && !field.Visibility.ShowInMatches {
		return hiddenValue
	}
	return value
}

func labelOf(field entities.PersonField, key string) string {
	if field.Label != "" {
		return field.Label
	}
	return key
}

// upTheChain follows a person field such as reports_to from first, the
// starter's own value, up to levels in all: 2 is the starter's manager's
// manager. A chain that ends early, or comes back on itself, finds nobody.
func upTheChain(label, key, first string, levels int, facts Facts, byKey map[string]entities.PersonField) (allowed []string, described, nobody string) {
	if facts.Person == nil {
		return nil, "", fmt.Sprintf("the %s chain cannot be read", key)
	}
	seen := []string{strings.ToLower(first)}
	value := first
	for level := 2; level <= levels; level++ {
		person, ok := facts.Person(value)
		if !ok {
			return nil, "", fmt.Sprintf("%s, %d up the starter's %s, is not an active person of this project", value, level-1, key)
		}
		next := person[key]
		if next == "" {
			return nil, "", fmt.Sprintf("the starter's %s chain ends at %s, %d up", key, value, level-1)
		}
		if slices.Contains(seen, strings.ToLower(next)) {
			return nil, "", fmt.Sprintf("the starter's %s chain comes back to %s", key, next)
		}
		seen = append(seen, strings.ToLower(next))
		value = next
	}
	return []string{value}, fmt.Sprintf("%s is the starter's %s, %d up (%s)", label, key, levels, shown(byKey[key], value)), ""
}
