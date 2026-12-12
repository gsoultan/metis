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
// A match of several rules lists them in order, each with its conditions on
// the request and on the person:
//
//	<metis:match pick="first" team="HR" escalateAfter="PT8H" skipAway="true">
//	  <metis:rule name="Large amounts">
//	    <metis:when variable="amount" op="above" value="100000000"/>
//	    <metis:where field="grade" op="at_least" value="Director"/>
//	  </metis:rule>
//	  <metis:rule>
//	    <metis:where field="location" op="same_as_starter"/>
//	  </metis:rule>
//	</metis:match>
//
// An extension element rather than an expression, so a rule from a file is
// the same data the designer saves, checked at deploy as that is.
type bpmnMatch struct {
	IncludeStarter  string           `xml:"includeStarter,attr,omitempty"`
	ExcludeDeciders string           `xml:"excludeDeciders,attr,omitempty"`
	FallbackTeam    string           `xml:"fallbackTeam,attr,omitempty"`
	StarterDetails  string           `xml:"starterDetails,attr,omitempty"`
	Pick            string           `xml:"pick,attr,omitempty"`
	Team            string           `xml:"team,attr,omitempty"`
	EscalateAfter   string           `xml:"escalateAfter,attr,omitempty"`
	SkipAway        string           `xml:"skipAway,attr,omitempty"`
	Where           []bpmnMatchWhere `xml:"where"`
	MetisWhere      []bpmnMatchWhere `xml:"metis:where"`
	Rules           []bpmnMatchRule  `xml:"rule"`
	MetisRules      []bpmnMatchRule  `xml:"metis:rule"`
}

type bpmnMatchRule struct {
	Name       string           `xml:"name,attr,omitempty"`
	When       []bpmnMatchWhen  `xml:"when"`
	MetisWhen  []bpmnMatchWhen  `xml:"metis:when"`
	Where      []bpmnMatchWhere `xml:"where"`
	MetisWhere []bpmnMatchWhere `xml:"metis:where"`
}

type bpmnMatchWhen struct {
	Variable    string           `xml:"variable,attr,omitempty"`
	Starter     string           `xml:"starter,attr,omitempty"`
	Op          string           `xml:"op,attr"`
	Value       string           `xml:"value,attr,omitempty"`
	To          string           `xml:"to,attr,omitempty"`
	Values      []bpmnMatchValue `xml:"value"`
	MetisValues []bpmnMatchValue `xml:"metis:value"`
}

type bpmnMatchWhere struct {
	Field        string           `xml:"field,attr"`
	Op           string           `xml:"op,attr"`
	Value        string           `xml:"value,attr,omitempty"`
	StarterField string           `xml:"starterField,attr,omitempty"`
	Variable     string           `xml:"variable,attr,omitempty"`
	To           string           `xml:"to,attr,omitempty"`
	Levels       int              `xml:"levels,attr,omitempty"`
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
		Pick:            strings.TrimSpace(m.Pick),
		Team:            strings.TrimSpace(m.Team),
		EscalateAfter:   strings.TrimSpace(m.EscalateAfter),
		SkipAway:        isTrue(m.SkipAway),
		Where:           importedWhere(m.Where),
	}
	for _, r := range m.Rules {
		imported := entities.MatchRule{Name: strings.TrimSpace(r.Name), Where: importedWhere(r.Where)}
		for _, w := range r.When {
			imported.When = append(imported.When, entities.RequestCondition{
				Variable: strings.TrimSpace(w.Variable), Starter: strings.TrimSpace(w.Starter),
				Op: strings.TrimSpace(w.Op), Value: w.Value, To: w.To, Values: valueTexts(w.Values),
			})
		}
		rule.Rules = append(rule.Rules, imported)
	}
	return asProperty(rule)
}

func importedWhere(where []bpmnMatchWhere) []entities.MatchCondition {
	var out []entities.MatchCondition
	for _, w := range where {
		out = append(out, entities.MatchCondition{
			Field: strings.TrimSpace(w.Field), Op: strings.TrimSpace(w.Op), Value: w.Value, To: w.To,
			StarterField: strings.TrimSpace(w.StarterField), Variable: strings.TrimSpace(w.Variable),
			Levels: w.Levels, Values: valueTexts(w.Values),
		})
	}
	return out
}

func valueTexts(values []bpmnMatchValue) []string {
	var out []string
	for _, v := range values {
		out = append(out, strings.TrimSpace(v.Text))
	}
	return out
}

func exportedWhere(conditions []entities.MatchCondition) []bpmnMatchWhere {
	var out []bpmnMatchWhere
	for _, c := range conditions {
		out = append(out, bpmnMatchWhere{
			Field: c.Field, Op: c.Op, Value: c.Value, To: c.To,
			StarterField: c.StarterField, Variable: c.Variable, Levels: c.Levels, MetisValues: exportedValues(c.Values),
		})
	}
	return out
}

func exportedValues(values []string) []bpmnMatchValue {
	var out []bpmnMatchValue
	for _, v := range values {
		out = append(out, bpmnMatchValue{Text: v})
	}
	return out
}

// withExportedMatch adds a step's rule to what its form already wrote.
func withExportedMatch(ext *bpmnExtensionElements, n *entities.Node) *bpmnExtensionElements {
	rule, named, err := entities.PeopleMatchOf(*n)
	if err != nil || !named {
		return ext
	}
	match := &bpmnMatch{FallbackTeam: rule.FallbackGroup, StarterDetails: rule.StarterDetails, Pick: rule.Pick, Team: rule.Team, EscalateAfter: rule.EscalateAfter}
	if rule.SkipAway {
		match.SkipAway = "true"
	}
	if rule.IncludeStarter {
		match.IncludeStarter = "true"
	}
	if rule.ExcludeDeciders {
		match.ExcludeDeciders = "true"
	}
	match.MetisWhere = exportedWhere(rule.Where)
	for _, r := range rule.Rules {
		exported := bpmnMatchRule{Name: r.Name, MetisWhere: exportedWhere(r.Where)}
		for _, c := range r.When {
			exported.MetisWhen = append(exported.MetisWhen, bpmnMatchWhen{
				Variable: c.Variable, Starter: c.Starter, Op: c.Op, Value: c.Value, To: c.To,
				MetisValues: exportedValues(c.Values),
			})
		}
		match.MetisRules = append(match.MetisRules, exported)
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
