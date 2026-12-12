package impl

import (
	"reflect"
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

// A people-match rule travels in a BPMN file both ways, so a process built
// in a modeller or by the SDK names its approvers as the designer would.
func TestAPeopleMatchSurvivesTheRoundTrip(t *testing.T) {
	parser := &BPMNXMLParser{}
	src := `<?xml version="1.0" encoding="UTF-8"?>
<definitions xmlns="http://www.omg.org/spec/BPMN/20100524/MODEL"
             xmlns:metis="https://github.com/gsoultan/metis/schema/bpmn">
  <process id="p" isExecutable="true">
    <userTask id="approve">
      <extensionElements>
        <metis:match fallbackTeam="finance-approvers" starterDetails="now" excludeDeciders="true">
          <metis:where field="grade" op="at_least" value="Manager"/>
          <metis:where field="department" op="same_as_starter"/>
          <metis:where field="location" op="one_of"><metis:value>Jakarta</metis:value><metis:value>Bandung, West Java</metis:value></metis:where>
          <metis:where field="username" op="same_as_starter" starterField="reports_to"/>
        </metis:match>
      </extensionElements>
    </userTask>
  </process>
</definitions>`
	want := entities.PeopleMatch{
		Where: []entities.MatchCondition{
			{Field: "grade", Op: entities.MatchAtLeast, Value: "Manager"},
			{Field: "department", Op: entities.MatchSameAsStarter},
			{Field: "location", Op: entities.MatchOneOf, Values: []string{"Jakarta", "Bandung, West Java"}},
			{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to"},
		},
		ExcludeDeciders: true, FallbackGroup: "finance-approvers", StarterDetails: entities.StarterNow,
	}

	def, err := parser.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	checkMatch(t, def, want, "after import")

	out, err := parser.Export(def)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.Contains(string(out), `<metis:match`) {
		t.Fatalf("the export carries no metis:match:\n%s", out)
	}
	again, err := parser.Parse(strings.NewReader(string(out)))
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	checkMatch(t, again, want, "after the round trip")
}

func checkMatch(t *testing.T, def *entities.ProcessDefinition, want entities.PeopleMatch, stage string) {
	t.Helper()
	for _, n := range def.Nodes {
		if n.ID != "approve" {
			continue
		}
		got, named, err := entities.PeopleMatchOf(*n)
		if err != nil || !named || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: match %+v (named %v, %v); want %+v", stage, got, named, err, want)
		}
		return
	}
	t.Fatalf("%s: no approve step", stage)
}

// A match of several rules keeps its order, its request conditions and its
// team through a BPMN file.
func TestRulesInOrderSurviveTheRoundTrip(t *testing.T) {
	parser := &BPMNXMLParser{}
	src := `<?xml version="1.0" encoding="UTF-8"?>
<definitions xmlns="http://www.omg.org/spec/BPMN/20100524/MODEL"
             xmlns:metis="https://github.com/gsoultan/metis/schema/bpmn">
  <process id="p" isExecutable="true">
    <userTask id="approve">
      <extensionElements>
        <metis:match pick="first" team="HR" escalateAfter="PT8H" skipAway="true">
          <metis:rule name="Large amounts">
            <metis:when variable="amount" op="between" value="100000000" to="500000000"/>
            <metis:when starter="location" op="one_of"><metis:value>HO</metis:value><metis:value>Branch 1</metis:value></metis:when>
            <metis:where field="grade" op="at_least" value="Director"/>
          </metis:rule>
          <metis:rule>
            <metis:where field="location" op="from_variable" variable="hrLocation"/>
          </metis:rule>
          <metis:rule name="Two up">
            <metis:where field="username" op="same_as_starter" starterField="reports_to" levels="2"/>
          </metis:rule>
        </metis:match>
      </extensionElements>
    </userTask>
  </process>
</definitions>`
	want := entities.PeopleMatch{
		Pick:          entities.PickFirst,
		Team:          "HR",
		EscalateAfter: "PT8H",
		SkipAway:      true,
		Rules: []entities.MatchRule{
			{
				Name: "Large amounts",
				When: []entities.RequestCondition{
					{Variable: "amount", Op: entities.MatchBetween, Value: "100000000", To: "500000000"},
					{Starter: "location", Op: entities.MatchOneOf, Values: []string{"HO", "Branch 1"}},
				},
				Where: []entities.MatchCondition{{Field: "grade", Op: entities.MatchAtLeast, Value: "Director"}},
			},
			{Where: []entities.MatchCondition{{Field: "location", Op: entities.MatchFromVariable, Variable: "hrLocation"}}},
			{Name: "Two up", Where: []entities.MatchCondition{{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to", Levels: 2}}},
		},
	}

	def, err := parser.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	checkMatch(t, def, want, "after import")
	out, err := parser.Export(def)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	again, err := parser.Parse(strings.NewReader(string(out)))
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	checkMatch(t, again, want, "after the round trip")
}
