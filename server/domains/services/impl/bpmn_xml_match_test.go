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
