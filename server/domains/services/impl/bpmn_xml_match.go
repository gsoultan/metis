package impl

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/gsoultan/metis/server/domains/entities"
)

// bpmnMatch is a user task's people-match rule as a BPMN file carries it:
//
//	<metis:match fallbackTeam="finance-approvers">
//	  <metis:where field="grade" op="at_least" value="Manager"/>
//	  <metis:where field="department" op="same_as_starter"/>
//	</metis:match>
//
// An extension element rather than an expression, so a rule from a file is
// the same data the designer saves, checked at deploy as that is.
type bpmnMatch struct {
	IncludeStarter  string           `xml:"includeStarter,attr,omitempty"`
	ExcludeDeciders string           `xml:"excludeDeciders,attr,omitempty"`
	FallbackTeam    string           `xml:"fallbackTeam,attr,omitempty"`
	StarterDetails  string           `xml:"starterDetails,attr,omitempty"`
	Where           []bpmnMatchWhere `xml:"where"`
	MetisWhere      []bpmnMatchWhere `xml:"metis:where"`
}

type bpmnMatchWhere struct {
	Field        string           `xml:"field,attr"`
	Op           string           `xml:"op,attr"`
	Value        string           `xml:"value,attr,omitempty"`
	StarterField string           `xml:"starterField,attr,omitempty"`
	Variable     string           `xml:"variable,attr,omitempty"`
	Values       []bpmnMatchValue `xml:"value"`
	MetisValues  []bpmnMatchValue `xml:"metis:value"`
}

type bpmnMatchValue struct {
	Text string `xml:",chardata"`
}

// importedMatch is the rule a step's <extensionElements> carries, nil when it
// carries none. It is returned as the designer would save it, so the deploy
// reads it, and checks it, as it does any other.
func importedMatch(ext *bpmnExtensionElements) map[string]any {
	if ext == nil || ext.Match == nil {
		return nil
	}
	m := ext.Match
	rule := entities.PeopleMatch{
		IncludeStarter:  isTrue(m.IncludeStarter),
		ExcludeDeciders: isTrue(m.ExcludeDeciders),
		FallbackGroup:   strings.TrimSpace(m.FallbackTeam),
		StarterDetails:  strings.TrimSpace(m.StarterDetails),
	}
	for _, w := range m.Where {
		condition := entities.MatchCondition{
			Field: strings.TrimSpace(w.Field), Op: strings.TrimSpace(w.Op), Value: w.Value,
			StarterField: strings.TrimSpace(w.StarterField), Variable: strings.TrimSpace(w.Variable),
		}
		for _, v := range w.Values {
			condition.Values = append(condition.Values, strings.TrimSpace(v.Text))
		}
		rule.Where = append(rule.Where, condition)
	}
	return asProperty(rule)
}

// withExportedMatch adds a step's rule to what its form already wrote.
func withExportedMatch(ext *bpmnExtensionElements, n *entities.Node) *bpmnExtensionElements {
	rule, named, err := entities.PeopleMatchOf(*n)
	if err != nil || !named {
		return ext
	}
	match := &bpmnMatch{FallbackTeam: rule.FallbackGroup, StarterDetails: rule.StarterDetails}
	if rule.IncludeStarter {
		match.IncludeStarter = "true"
	}
	if rule.ExcludeDeciders {
		match.ExcludeDeciders = "true"
	}
	for _, c := range rule.Where {
		where := bpmnMatchWhere{Field: c.Field, Op: c.Op, Value: c.Value, StarterField: c.StarterField, Variable: c.Variable}
		for _, v := range c.Values {
			where.MetisValues = append(where.MetisValues, bpmnMatchValue{Text: v})
		}
		match.MetisWhere = append(match.MetisWhere, where)
	}
	if ext == nil {
		ext = &bpmnExtensionElements{}
	}
	ext.MetisMatch = match
	return ext
}

// asProperty is a rule as a node property holds it once read from JSON.
func asProperty(rule entities.PeopleMatch) map[string]any {
	encoded, err := json.Marshal(rule)
	if err != nil {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(encoded, &out) != nil {
		return nil
	}
	return out
}

func isTrue(text string) bool {
	yes, err := strconv.ParseBool(strings.TrimSpace(text))
	return err == nil && yes
}
