package peoplematch

import (
	"testing"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// projectFields has no field of its own for title, roles or reports_to, so
// those read the built-in details.
var projectFields = []entities.PersonField{
	{Key: "department", Label: "Department", Kind: entities.PersonFieldText, Position: 1},
}

func placed(username string, roles []string, positions ...entities.PersonPosition) entities.WorkflowUser {
	return entities.WorkflowUser{Username: username, Active: true, Roles: roles, Positions: positions}
}

func held(title, manager string, main bool) entities.PersonPosition {
	p := entities.PersonPosition{Title: title, Main: main, Held: true}
	if manager != "" {
		p.ReportsTo = &entities.PersonRef{Username: manager}
	}
	return p
}

func TestATitleOfAnyHeldPositionMatches(t *testing.T) {
	rule := where(entities.MatchCondition{Field: entities.MatchTitle, Op: entities.MatchOneOf, Values: []string{"Buyer", "Approver"}})
	if err := Validate(rule, projectFields); err != nil {
		t.Fatalf("title is built in, so the rule is valid: %v", err)
	}
	plan := Resolve(rule.Where, projectFields, Facts{})
	if len(plan.Exact) != 0 {
		t.Fatalf("a built-in detail is not in the stored fields, so it must not narrow the lookup: %v", plan.Exact)
	}
	ended := held("approver", "", false)
	ended.Held = false
	cases := []struct {
		name string
		who  entities.WorkflowUser
		want bool
	}{
		{"main position", placed("ana", nil, held("Buyer", "", true)), true},
		{"second position, case ignored", placed("budi", nil, held("Clerk", "", true), held("approver", "", false)), true},
		{"ended position", placed("citra", nil, held("Clerk", "", true), ended), false},
		{"no position", placed("dewi", nil), false},
	}
	for _, c := range cases {
		if got := plan.Admits(c.who); got != c.want {
			t.Errorf("%s: admits = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAnyRoleMatches(t *testing.T) {
	rule := where(entities.MatchCondition{Field: entities.MatchRoles, Op: entities.MatchIs, Value: "Approver"})
	if err := Validate(rule, projectFields); err != nil {
		t.Fatal(err)
	}
	plan := Resolve(rule.Where, projectFields, Facts{})
	if !plan.Admits(placed("ana", []string{"Buyer", "Approver"})) {
		t.Error("a person holding the role among others is offered the task")
	}
	if plan.Admits(placed("budi", []string{"Buyer"})) {
		t.Error("a person without the role is not")
	}
}

func TestTheStartersManagerIsTheirMainPositionsManager(t *testing.T) {
	starter := placed("budi", nil, held("Clerk", "agus", false), held("Buyer", "hana", true))
	facts := Facts{Starter: PersonFacts(starter, projectFields)}
	rule := where(entities.MatchCondition{Field: entities.MatchUsername, Op: entities.MatchSameAsStarter, StarterField: entities.MatchReportsTo})
	if err := Validate(rule, projectFields); err != nil {
		t.Fatal(err)
	}
	plan := Resolve(rule.Where, projectFields, facts)
	if plan.Username != "hana" {
		t.Fatalf("the manager of the main position is hana, got %q (%s)", plan.Username, plan.Nobody)
	}
}

func TestReportsToGoesUpTheChain(t *testing.T) {
	people := map[string]entities.WorkflowUser{
		"hana": placed("hana", nil, held("Manager", "rudi", true)),
		"rudi": placed("rudi", nil, held("Director", "", true)),
	}
	starter := placed("budi", nil, held("Buyer", "hana", true))
	facts := Facts{
		Starter: PersonFacts(starter, projectFields),
		Person: func(username string) (map[string]string, bool) {
			p, ok := people[username]
			return PersonFacts(p, projectFields), ok
		},
	}
	rule := where(entities.MatchCondition{Field: entities.MatchUsername, Op: entities.MatchSameAsStarter, StarterField: entities.MatchReportsTo, Levels: 2})
	if err := Validate(rule, projectFields); err != nil {
		t.Fatal(err)
	}
	if plan := Resolve(rule.Where, projectFields, facts); plan.Username != "rudi" {
		t.Fatalf("two levels up from budi is rudi, got %q (%s)", plan.Username, plan.Nobody)
	}
}

func TestAProjectsOwnFieldKeepsItsKey(t *testing.T) {
	// testFields defines reports_to as the project's own field, as projects
	// did before it was built in: rules keep reading the person's field.
	rule := where(entities.MatchCondition{Field: entities.MatchReportsTo, Op: entities.MatchIs, Value: "agus"})
	plan := Resolve(rule.Where, testFields, Facts{})
	own := person("ana", map[string]string{"reports_to": "agus"})
	own.Positions = []entities.PersonPosition{held("Buyer", "hana", true)}
	if !plan.Admits(own) {
		t.Error("the project's own reports_to field is read")
	}
	if plan.Exact["reports_to"] != "agus" {
		t.Errorf("the project's own person field still narrows the lookup: %v", plan.Exact)
	}
	if got := PersonFacts(own, testFields)["reports_to"]; got != "agus" {
		t.Errorf("the project's own field is what a rule reads of a person, got %q", got)
	}
}

func TestStarterFieldsCarryTheMainPosition(t *testing.T) {
	starter := placed("budi", []string{"Buyer"}, held("Clerk", "agus", false), held("Lead buyer", "hana", true))
	starter.Fields = map[string]string{"department": "Finance"}
	got := StarterFields(starter, projectFields)
	if got["title"] != "Lead buyer" || got["reports_to"] != "hana" || got["department"] != "Finance" {
		t.Errorf("starter fields = %v", got)
	}
	if _, ok := got["username"]; ok {
		t.Error("the starter's username is not one of their fields")
	}
}

func TestHeldAtReadsTheDates(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Hour), now.Add(time.Hour)
	if !entities.HeldAt(now, nil, nil) || !entities.HeldAt(now, &before, &after) {
		t.Error("a position without dates, or around now, is held")
	}
	if entities.HeldAt(now, &after, nil) || entities.HeldAt(now, nil, &before) {
		t.Error("a position not started or already ended is not held")
	}
}

func TestAUnitTestTakesSeveralUnits(t *testing.T) {
	ok := where(entities.MatchCondition{Field: entities.MatchGroup, Op: entities.MatchInGroup, Values: []string{"Finance", "Sales"}})
	if err := Validate(ok, projectFields); err != nil {
		t.Fatalf("several units are valid: %v", err)
	}
	if got := GroupNames(entities.MatchCondition{Value: " Finance ", Values: []string{"finance", "Sales", ""}}); len(got) != 2 {
		t.Errorf("names = %v, want Finance and Sales", got)
	}
	head := where(entities.MatchCondition{Field: entities.MatchGroupRole, Op: entities.MatchHeadOf, Values: []string{"Finance"}})
	if err := Validate(head, projectFields); err == nil {
		t.Error("head of takes one unit")
	}
}
