package peoplematch

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gsoultan/metis/server/domains/entities"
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
}

// Resolve reads a rule against the facts of one run.
func Resolve(rule entities.PeopleMatch, fields []entities.PersonField, facts Facts) Plan {
	byKey := fieldsByKey(fields)
	plan := Plan{Exact: map[string]string{}}
	for _, c := range rule.Where {
		field := byKey[c.Field]
		kind := field.Kind
		if c.Field == entities.MatchUsername {
			kind = entities.PersonFieldPerson
		}
		label := labelOf(field, c.Field)
		allowed, described, nobody := allowedValues(c, field, kind, label, facts)
		if nobody != "" {
			plan.Nobody = nobody
			return plan
		}
		plan.Described = append(plan.Described, described)
		plan.tests = append(plan.tests, test{field: c.Field, allowed: allowed, fold: kind == entities.PersonFieldText || kind == ""})
		if len(allowed) != 1 || kind == entities.PersonFieldText || kind == "" {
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

func allowedValues(c entities.MatchCondition, field entities.PersonField, kind, label string, facts Facts) (allowed []string, described, nobody string) {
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
		return []string{value}, fmt.Sprintf("%s is the starter's %s (%s)", label, key, value), ""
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
		return []string{value}, fmt.Sprintf("%s is %s's (%s)", label, username, value), ""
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
		held := person.Fields[t.field]
		if t.field == entities.MatchUsername {
			held = person.Username
		}
		if held == "" || !contains(t.allowed, held, t.fold) {
			return false
		}
	}
	return true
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

// PersonFacts is a person's details in the shape a rule reads.
func PersonFacts(person entities.WorkflowUser) map[string]string {
	out := make(map[string]string, len(person.Fields)+1)
	for key, value := range person.Fields {
		out[key] = value
	}
	out[entities.MatchUsername] = person.Username
	return out
}

func labelOf(field entities.PersonField, key string) string {
	if field.Label != "" {
		return field.Label
	}
	return key
}
