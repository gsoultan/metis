package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

// largeAmountsToSales is two rules in order: a request above 1000 goes to
// the managers in Sales, any other to the starter's department.
var largeAmountsToSales = entities.PeopleMatch{Rules: []entities.MatchRule{
	{
		Name: "Large amounts",
		When: []entities.RequestCondition{{Variable: "amount", Op: entities.MatchAbove, Value: "1000"}},
		Where: []entities.MatchCondition{
			{Field: "department", Op: entities.MatchIs, Value: "Sales"},
			{Field: "grade", Op: entities.MatchAtLeast, Value: "Manager"},
		},
	},
	{Name: "Everything else", Where: []entities.MatchCondition{{Field: "department", Op: entities.MatchSameAsStarter}}},
}}

// The first rule that is for the request, and finds somebody, chooses; the
// timeline says which rule it was.
func TestTheFirstRuleThatFindsSomebodyChooses(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	if err := w.deployMatch(t, "rules", largeAmountsToSales); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if got := candidates(w.approvalWith(t, "rules", map[string]any{"amount": 5000}, nil)); got != "tono" {
		t.Errorf("a large amount went to %q; want tono", got)
	}
	if got := candidates(w.approvalWith(t, "rules", map[string]any{"amount": 10}, nil)); got != "agus,hana" {
		t.Errorf("a small amount went to %q; want the starter's department, agus and hana", got)
	}
	if got := candidates(w.approvalWith(t, "rules", nil, nil)); got != "agus,hana" {
		t.Errorf("a request with no amount went to %q; want the rule for everything else", got)
	}

	everyone := largeAmountsToSales
	everyone.Pick = entities.PickAll
	if err := w.deployMatch(t, "everyone", everyone); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if got := candidates(w.approvalWith(t, "everyone", map[string]any{"amount": 5000}, nil)); got != "agus,hana,tono" {
		t.Errorf("everyone from every rule is %q; want agus, hana and tono", got)
	}
}

// A match limited to a team offers the task to nobody outside it.
func TestAMatchLimitedToATeam(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	if code, _, raw := w.setGroups(t, w.userToken, ids["hana"], map[string]any{"groups": []string{"approvers"}}); code != http.StatusOK {
		t.Fatalf("put hana in approvers: %d %s", code, raw)
	}
	team := entities.PeopleMatch{Team: "approvers", Rules: []entities.MatchRule{
		{Where: []entities.MatchCondition{{Field: "department", Op: entities.MatchSameAsStarter}}},
	}}
	if err := w.deployMatch(t, "team", team); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if got := candidates(w.approval(t, "team", nil)); got != "hana" {
		t.Errorf("the team's match went to %q; want hana alone", got)
	}
}

// A designer tries a rule before deploying it: who a request would go to,
// and which rule chose them.
func TestTryingARule(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	try := func(body map[string]any) (int, entities.MatchOutcome, string) {
		code, raw := w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+w.project.String(), w.userToken, body)
		var out struct {
			Outcome entities.MatchOutcome `json:"outcome"`
		}
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				t.Fatalf("read %s: %v", raw, err)
			}
		}
		return code, out.Outcome, raw
	}

	code, outcome, raw := try(map[string]any{"match": largeAmountsToSales, "starter": "dana", "variables": map[string]any{"amount": 10}})
	if code != http.StatusOK {
		t.Fatalf("try: %d %s", code, raw)
	}
	if outcome.RuleNumber != 2 || len(outcome.Usernames) != 2 || len(outcome.Tried) != 1 {
		t.Errorf("a small amount by dana: %+v; want rule 2 offering to agus and hana, after rule 1 was not for it", outcome)
	}

	code, _, _ = try(map[string]any{"match": entities.PeopleMatch{Where: []entities.MatchCondition{{Field: "office", Op: entities.MatchIs, Value: "x"}}}})
	if code != http.StatusBadRequest {
		t.Errorf("a rule naming no field was tried: %d", code)
	}
	code, _, _ = try(map[string]any{"match": largeAmountsToSales, "starter": "ghost"})
	if code != http.StatusBadRequest {
		t.Errorf("a starter who is nobody was tried: %d", code)
	}
}

// While a run is still on an earlier step, anyone who may read it can ask
// who a later step would go to now.
func TestWhoWouldGetALaterStep(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	if err := w.deployMatch(t, "ahead", largeAmountsToSales); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	code, body, id := w.start(t, "ahead", map[string]any{"amount": 5000})
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, body)
	}
	ask := func(step string) (int, entities.StepCandidates, string) {
		code, raw := w.do(t, http.MethodGet, "/api/v1/instances/"+id.String()+"/steps/"+step+"/candidates", w.userToken, nil)
		var out struct {
			Candidates entities.StepCandidates `json:"candidates"`
		}
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				t.Fatalf("read %s: %v", raw, err)
			}
		}
		return code, out.Candidates, raw
	}
	code, got, raw := ask("approve")
	if code != http.StatusOK {
		t.Fatalf("ask: %d %s", code, raw)
	}
	if got.Match == nil || len(got.Match.Usernames) != 1 || got.Match.Usernames[0] != "tono" || got.Match.RuleNumber != 1 {
		t.Errorf("the approval step would go to %+v; want tono by rule 1", got.Match)
	}
	if code, got, _ := ask("submit"); code != http.StatusOK || got.Assignee != "dana" {
		t.Errorf("the submit step would go to %q (%d); want dana", got.Assignee, code)
	}
	if code, _, _ := ask("nowhere"); code != http.StatusNotFound {
		t.Errorf("a step the process does not have: %d; want 404", code)
	}
	if code, _, _ := ask("end"); code != http.StatusBadRequest {
		t.Errorf("an end event: %d; want 400", code)
	}
}
