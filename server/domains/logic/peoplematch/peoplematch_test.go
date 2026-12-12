package peoplematch

import (
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

var testFields = []entities.PersonField{
	{Key: "department", Label: "Department", Kind: entities.PersonFieldText},
	{Key: "grade", Label: "Grade", Kind: entities.PersonFieldChoice, Options: []string{"Staff", "Supervisor", "Manager", "Head"}},
	{Key: "unit_head", Label: "Unit head", Kind: entities.PersonFieldYesNo},
	{Key: "reports_to", Label: "Reports to", Kind: entities.PersonFieldPerson},
}

func where(cs ...entities.MatchCondition) entities.PeopleMatch {
	return entities.PeopleMatch{Where: cs}
}

func TestValidateRefusesWhatCannotBeRead(t *testing.T) {
	cases := map[string]entities.PeopleMatch{
		"no conditions":       {},
		"unknown field":       where(entities.MatchCondition{Field: "office", Op: entities.MatchIs, Value: "x"}),
		"unknown test":        where(entities.MatchCondition{Field: "grade", Op: "like", Value: "x"}),
		"not a grade":         where(entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "Boss"}),
		"at least on text":    where(entities.MatchCondition{Field: "department", Op: entities.MatchAtLeast, Value: "x"}),
		"yes on a choice":     where(entities.MatchCondition{Field: "grade", Op: entities.MatchIsYes}),
		"bad variable":        where(entities.MatchCondition{Field: "department", Op: entities.MatchSameAsPerson, Variable: "a b"}),
		"unknown starter key": where(entities.MatchCondition{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "boss"}),
		"bad moment":          {Where: []entities.MatchCondition{{Field: "grade", Op: entities.MatchIs, Value: "Head"}}, StarterDetails: "later"},
	}
	for name, rule := range cases {
		if err := Validate(rule, testFields); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := entities.PeopleMatch{Where: []entities.MatchCondition{
		{Field: "grade", Op: entities.MatchAtLeast, Value: "manager"},
		{Field: "department", Op: entities.MatchSameAsStarter},
		{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to"},
		{Field: "unit_head", Op: entities.MatchIsYes},
	}, StarterDetails: entities.StarterNow}
	if err := Validate(ok, testFields); err != nil {
		t.Fatalf("a usable rule was refused: %v", err)
	}
}

func person(username string, fields map[string]string) entities.WorkflowUser {
	return entities.WorkflowUser{Username: username, Active: true, Fields: fields}
}

func TestAManagerInTheStartersDepartment(t *testing.T) {
	rule := where(
		entities.MatchCondition{Field: "grade", Op: entities.MatchAtLeast, Value: "manager"},
		entities.MatchCondition{Field: "department", Op: entities.MatchSameAsStarter},
	)
	plan := Resolve(rule.Where, testFields, Facts{Starter: map[string]string{"username": "budi", "department": "Finance"}})
	if plan.Nobody != "" {
		t.Fatalf("nobody: %s", plan.Nobody)
	}
	if len(plan.Exact) != 0 {
		t.Fatalf("a text field or a range was used to narrow the lookup: %v", plan.Exact)
	}
	for _, c := range []struct {
		who  entities.WorkflowUser
		want bool
	}{
		{person("agus", map[string]string{"grade": "Manager", "department": "finance"}), true},
		{person("hana", map[string]string{"grade": "Head", "department": "Finance"}), true},
		{person("sari", map[string]string{"grade": "Supervisor", "department": "Finance"}), false},
		{person("tono", map[string]string{"grade": "Manager", "department": "Sales"}), false},
		{person("rudi", map[string]string{"department": "Finance"}), false},
		{entities.WorkflowUser{Username: "lina", Fields: map[string]string{"grade": "Head", "department": "Finance"}}, false},
	} {
		if got := plan.Admits(c.who); got != c.want {
			t.Errorf("%s: admitted %v, want %v", c.who.Username, got, c.want)
		}
	}
	if got := strings.Join(plan.Described, "; "); got != "Grade at or above Manager; Department is the starter's department (Finance)" {
		t.Errorf("described as %q", got)
	}
}

func TestTheStartersManager(t *testing.T) {
	rule := where(entities.MatchCondition{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to"})
	plan := Resolve(rule.Where, testFields, Facts{Starter: map[string]string{"username": "budi", "reports_to": "agus"}})
	if plan.Username != "agus" || !plan.Admits(person("agus", nil)) || plan.Admits(person("hana", nil)) {
		t.Fatalf("plan %+v", plan)
	}
	plan = Resolve(rule.Where, testFields, Facts{Starter: map[string]string{"username": "budi"}})
	if plan.Nobody != "the starter has no reports_to" {
		t.Fatalf("a starter with no manager read as %q", plan.Nobody)
	}
}

func TestUpTheChain(t *testing.T) {
	managers := map[string]string{"agus": "tono", "tono": "rina", "rina": "agus"}
	facts := Facts{
		Starter: map[string]string{"username": "budi", "reports_to": "agus"},
		Person: func(username string) (map[string]string, bool) {
			return map[string]string{"reports_to": managers[username]}, true
		},
	}
	up := func(levels int) Plan {
		return Resolve([]entities.MatchCondition{{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to", Levels: levels}}, testFields, facts)
	}
	if plan := up(2); plan.Username != "tono" {
		t.Errorf("two up is %+v; want tono", plan)
	}
	if plan := up(3); plan.Username != "rina" {
		t.Errorf("three up is %+v; want rina", plan)
	}
	if plan := up(4); plan.Nobody == "" {
		t.Errorf("a chain that comes back to agus found %q", plan.Username)
	}
	for name, c := range map[string]entities.MatchCondition{
		"levels on a fixed value":    {Field: "grade", Op: entities.MatchIs, Value: "Manager", Levels: 2},
		"too many levels":            {Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to", Levels: MaxLevels + 1},
		"levels on a field of words": {Field: "department", Op: entities.MatchSameAsStarter, Levels: 2},
	} {
		if err := Validate(where(c), testFields); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := Validate(where(entities.MatchCondition{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to", Levels: 2}), testFields); err != nil {
		t.Errorf("two up: %v", err)
	}
}

func TestExactValuesNarrowTheLookup(t *testing.T) {
	rule := where(
		entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "head"},
		entities.MatchCondition{Field: "unit_head", Op: entities.MatchIsYes},
	)
	plan := Resolve(rule.Where, testFields, Facts{})
	if plan.Exact["grade"] != "Head" || plan.Exact["unit_head"] != "yes" {
		t.Fatalf("exact %v", plan.Exact)
	}
	contradiction := where(
		entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "Head"},
		entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "Staff"},
	)
	if Resolve(contradiction.Where, testFields, Facts{}).Nobody == "" {
		t.Fatal("two grades at once matched somebody")
	}
}

func TestSameAsAPersonInAVariable(t *testing.T) {
	rule := where(entities.MatchCondition{Field: "department", Op: entities.MatchSameAsPerson, Variable: "requestFor"})
	lookup := func(username string) (map[string]string, bool) {
		if username == "dewi" {
			return map[string]string{"username": "dewi", "department": "Legal"}, true
		}
		return nil, false
	}
	plan := Resolve(rule.Where, testFields, Facts{Variables: map[string]any{"requestFor": "dewi"}, Person: lookup})
	if !plan.Admits(person("x", map[string]string{"department": "Legal"})) {
		t.Fatalf("plan %+v", plan)
	}
	if Resolve(rule.Where, testFields, Facts{Variables: map[string]any{"requestFor": "ghost"}, Person: lookup}).Nobody == "" {
		t.Fatal("a person who is not there matched")
	}
}

func TestNoStarterMatchesNobodyRelativeToThem(t *testing.T) {
	rule := where(entities.MatchCondition{Field: "department", Op: entities.MatchSameAsStarter})
	if Resolve(rule.Where, testFields, Facts{}).Nobody == "" {
		t.Fatal("a run with no starter matched the starter's department")
	}
}

func TestStarterFacts(t *testing.T) {
	got := StarterFacts(map[string]any{"username": "budi", "department": "Finance", "teams": []any{"a"}})
	if got["username"] != "budi" || got["department"] != "Finance" || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	if StarterFacts(map[string]any{"department": "Finance"}) != nil || StarterFacts("budi") != nil {
		t.Fatal("a starter with no username was read")
	}
}

func TestFieldsUsed(t *testing.T) {
	rule := where(
		entities.MatchCondition{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to"},
		entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "Head"},
		entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "Head"},
	)
	if got := strings.Join(FieldsUsed(rule), ","); got != "reports_to,grade" {
		t.Fatalf("got %s", got)
	}
}
