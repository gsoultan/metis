package peoplematch

import (
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

var ruleFields = append([]entities.PersonField{
	{Key: "location", Label: "Location", Kind: entities.PersonFieldChoice, Options: []string{"HO", "Branch 1", "Branch 2"}},
	{Key: "limit", Label: "Approval limit", Kind: entities.PersonFieldNumber},
}, testFields...)

var twoRules = []entities.MatchRule{
	{Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}},
	{Where: []entities.MatchCondition{{Field: "grade", Op: entities.MatchAtLeast, Value: "Manager"}}},
}

func TestValidateRules(t *testing.T) {
	refused := map[string]entities.PeopleMatch{
		"a rule offering to nobody": {Rules: []entities.MatchRule{{When: []entities.RequestCondition{{Variable: "amount", Op: entities.MatchAbove, Value: "1"}}}}},
		"above on a choice":         {Rules: []entities.MatchRule{{Where: []entities.MatchCondition{{Field: "grade", Op: entities.MatchAbove, Value: "1"}}}}},
		"above a word":              {Rules: []entities.MatchRule{{Where: []entities.MatchCondition{{Field: "limit", Op: entities.MatchAbove, Value: "lots"}}}}},
		"between upside down":       {Rules: []entities.MatchRule{{Where: []entities.MatchCondition{{Field: "limit", Op: entities.MatchBetween, Value: "10", To: "5"}}}}},
		"variable and starter":      {Rules: []entities.MatchRule{{When: []entities.RequestCondition{{Variable: "a", Starter: "grade", Op: entities.MatchIs, Value: "Staff"}}, Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}}}},
		"a starter's unknown field": {Rules: []entities.MatchRule{{When: []entities.RequestCondition{{Starter: "office", Op: entities.MatchIs, Value: "x"}}, Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}}}},
		"at least on a variable":    {Rules: []entities.MatchRule{{When: []entities.RequestCondition{{Variable: "grade", Op: entities.MatchAtLeast, Value: "x"}}, Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}}}},
		"a pick that is not one":    {Pick: "random", Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}},
		"from a bad variable":       {Where: []entities.MatchCondition{{Field: "location", Op: entities.MatchFromVariable, Variable: "1x"}}},
		"escalating one rule":       {EscalateAfter: "PT8H", Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}},
		"escalating everyone":       {EscalateAfter: "PT8H", Pick: entities.PickAll, Rules: twoRules},
		"escalating at a date":      {EscalateAfter: "2027-01-01", Rules: twoRules},
		"escalating in seconds":     {EscalateAfter: "PT10S", Rules: twoRules},
		"escalating in two years":   {EscalateAfter: "P2Y", Rules: twoRules},
	}
	for name, match := range refused {
		if err := Validate(match, ruleFields); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := Validate(entities.PeopleMatch{EscalateAfter: "PT8H", SkipAway: true, Rules: twoRules}, ruleFields); err != nil {
		t.Errorf("escalating after eight hours: %v", err)
	}
	accepted := entities.PeopleMatch{
		Pick: entities.PickFirst,
		Team: "HR",
		Rules: []entities.MatchRule{
			{
				Name: "Large amounts",
				When: []entities.RequestCondition{
					{Variable: "amount", Op: entities.MatchAbove, Value: "100,000,000"},
					{Starter: "grade", Op: entities.MatchAtLeast, Value: "Manager"},
				},
				Where: []entities.MatchCondition{{Field: "limit", Op: entities.MatchBetween, Value: "1", To: "1e9"}},
			},
			{Where: []entities.MatchCondition{{Field: "location", Op: entities.MatchFromVariable, Variable: "hrLocation"}}},
			{}, // everyone in HR
		},
	}
	if err := Validate(accepted, ruleFields); err != nil {
		t.Fatalf("usable rules were refused: %v", err)
	}
}

func TestApplies(t *testing.T) {
	facts := Facts{
		Starter:   map[string]string{"username": "fajar", "grade": "Manager", "location": "Branch 1"},
		Variables: map[string]any{"amount": float64(250_000_000), "urgent": true, "type": "Annual"},
	}
	cases := []struct {
		name string
		when []entities.RequestCondition
		want bool
	}{
		{"no conditions", nil, true},
		{"amount above", []entities.RequestCondition{{Variable: "amount", Op: entities.MatchAbove, Value: "100000000"}}, true},
		{"amount not above", []entities.RequestCondition{{Variable: "amount", Op: entities.MatchAbove, Value: "250000000"}}, false},
		{"amount between, ends included", []entities.RequestCondition{{Variable: "amount", Op: entities.MatchBetween, Value: "1", To: "250000000"}}, true},
		{"amount below", []entities.RequestCondition{{Variable: "amount", Op: entities.MatchBelow, Value: "1000"}}, false},
		{"a missing variable", []entities.RequestCondition{{Variable: "days", Op: entities.MatchAbove, Value: "1"}}, false},
		{"text, any case", []entities.RequestCondition{{Variable: "type", Op: entities.MatchIs, Value: "annual"}}, true},
		{"one of", []entities.RequestCondition{{Variable: "type", Op: entities.MatchOneOf, Values: []string{"Sick", "Annual"}}}, true},
		{"a yes", []entities.RequestCondition{{Variable: "urgent", Op: entities.MatchIsYes}}, true},
		{"a no", []entities.RequestCondition{{Variable: "urgent", Op: entities.MatchIsNo}}, false},
		{"starter at least", []entities.RequestCondition{{Starter: "grade", Op: entities.MatchAtLeast, Value: "Supervisor"}}, true},
		{"starter not at least", []entities.RequestCondition{{Starter: "grade", Op: entities.MatchAtLeast, Value: "Head"}}, false},
		{"starter's location", []entities.RequestCondition{{Starter: "location", Op: entities.MatchIs, Value: "branch 1"}}, true},
		{"all must hold", []entities.RequestCondition{
			{Starter: "location", Op: entities.MatchIs, Value: "Branch 1"},
			{Variable: "type", Op: entities.MatchIs, Value: "Sick"},
		}, false},
	}
	for _, c := range cases {
		got, why, _ := Applies(entities.MatchRule{When: c.when}, ruleFields, facts)
		if got != c.want {
			t.Errorf("%s: applies %v (%s); want %v", c.name, got, why, c.want)
		}
		if !got && why == "" {
			t.Errorf("%s: no reason given", c.name)
		}
	}
}

func TestNumbersAndVariablesOnThePerson(t *testing.T) {
	plan := Resolve([]entities.MatchCondition{
		{Field: "limit", Op: entities.MatchAbove, Value: "100"},
		{Field: "location", Op: entities.MatchFromVariable, Variable: "hrLocation"},
	}, ruleFields, Facts{Variables: map[string]any{"hrLocation": "branch 2"}})
	if plan.Nobody != "" {
		t.Fatalf("nobody: %s", plan.Nobody)
	}
	if plan.Exact["location"] != "Branch 2" {
		t.Errorf("the location from the variable is %q; want it in the option's spelling", plan.Exact["location"])
	}
	for name, c := range map[string]struct {
		limit string
		want  bool
	}{
		"above":    {"150", true},
		"the edge": {"100", false},
		"below":    {"99.5", false},
		"no limit": {"", false},
	} {
		p := person("x", map[string]string{"location": "Branch 2", "limit": c.limit})
		if plan.Admits(p) != c.want {
			t.Errorf("%s: admits %v; want %v", name, !c.want, c.want)
		}
	}
	if Resolve([]entities.MatchCondition{{Field: "location", Op: entities.MatchFromVariable, Variable: "hrLocation"}}, ruleFields, Facts{}).Nobody == "" {
		t.Error("a variable that holds nothing matched somebody")
	}
}

func TestRuleListReadsTheOldShape(t *testing.T) {
	old := entities.PeopleMatch{Where: []entities.MatchCondition{{Field: "unit_head", Op: entities.MatchIsYes}}}
	if rules := old.RuleList(); len(rules) != 1 || len(rules[0].Where) != 1 {
		t.Fatalf("a match written before rules reads as %+v", rules)
	}
	if FieldsUsed(entities.PeopleMatch{Rules: []entities.MatchRule{{
		When:  []entities.RequestCondition{{Starter: "grade", Op: entities.MatchIs, Value: "Staff"}},
		Where: []entities.MatchCondition{{Field: "location", Op: entities.MatchIs, Value: "HO"}},
	}}})[1] != "grade" {
		t.Error("a field the request conditions read is not counted as used")
	}
}
