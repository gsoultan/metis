package people_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// managersThenSales offers a request to the starter's department and, after
// escalateAfter, to the managers in Sales.
func managersThenSales(escalateAfter string, skipAway bool) entities.PeopleMatch {
	return entities.PeopleMatch{EscalateAfter: escalateAfter, SkipAway: skipAway, Rules: []entities.MatchRule{
		{Name: "Same department", Where: []entities.MatchCondition{startersDepartment}},
		{Name: "Sales managers", Where: []entities.MatchCondition{
			{Field: "department", Op: entities.MatchIs, Value: "Sales"},
			{Field: "grade", Op: entities.MatchAtLeast, Value: "Manager"},
		}},
	}}
}

func (w world) setAway(t *testing.T, username string, body any) (int, string) {
	t.Helper()
	return w.do(t, http.MethodPut, "/api/v1/participants/"+w.personID(t, username).String()+"/away?project_id="+w.project.String(), w.userToken, body)
}

// Somebody marked away is left out of a rule that skips people who are
// away; when everyone a rule finds is away, the next rule is tried.
func TestPeopleWhoAreAwaySkipped(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	if err := w.deployMatch(t, "away", managersThenSales("", true)); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	until := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	if code, body := w.setAway(t, "agus", map[string]any{"away": map[string]any{"until": "2001-01-01T00:00:00Z"}}); code != http.StatusBadRequest {
		t.Fatalf("away until a time passed: %d %s, want 400", code, body)
	}
	if code, body := w.setAway(t, "agus", map[string]any{"away": map[string]any{"until": until, "note": "annual leave"}}); code != http.StatusOK {
		t.Fatalf("mark agus away: %d %s", code, body)
	}
	if got := candidates(w.approval(t, "away", nil)); got != "hana" {
		t.Errorf("with agus away the task went to %q; want hana", got)
	}
	if code, body := w.setAway(t, "hana", map[string]any{"away": map[string]any{"until": until}}); code != http.StatusOK {
		t.Fatalf("mark hana away: %d %s", code, body)
	}
	if got := candidates(w.approval(t, "away", nil)); got != "tono" {
		t.Errorf("with all of Finance away the task went to %q; want the next rule, tono", got)
	}
	if code, body := w.setAway(t, "agus", map[string]any{"away": nil}); code != http.StatusOK {
		t.Fatalf("agus is back: %d %s", code, body)
	}
	if got := candidates(w.approval(t, "away", nil)); got != "agus" {
		t.Errorf("with agus back the task went to %q; want agus", got)
	}

	// A rule that does not skip people who are away still offers to them.
	if err := w.deployMatch(t, "away-kept", managersThenSales("", false)); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if got := candidates(w.approval(t, "away-kept", nil)); got != "agus,hana" {
		t.Errorf("a rule that keeps people who are away went to %q; want agus and hana", got)
	}
}

// A task nobody takes within escalate_after goes to the next rule; a task
// somebody took stays with them.
func TestATaskNobodyTakesGoesToTheNextRule(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	if err := w.deployMatch(t, "escalates", managersThenSales("PT1H", false)); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	waiting := w.approval(t, "escalates", nil)
	taken := w.approval(t, "escalates", nil)
	if got := candidates(waiting); got != "agus,hana" {
		t.Fatalf("offered first to %q; want agus and hana", got)
	}
	w.claim(t, taken, "hana")

	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	// Nothing is due yet: the hour has not passed.
	if err := w.svc.ProcessPendingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.task(t, waiting)); got != "agus,hana" {
		t.Fatalf("before the hour passed the task went to %q", got)
	}
	if _, err := w.conn.Main().Exec(t.Context(),
		"UPDATE jobs SET next_run_at = now() - interval '1 minute' WHERE type = 'offer_next_rule'", nil); err != nil {
		t.Fatalf("bring the escalations due: %v", err)
	}
	if err := w.svc.ProcessPendingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.task(t, waiting)); got != "tono" {
		t.Errorf("after the hour the waiting task went to %q; want the next rule, tono", got)
	}
	if fresh := w.task(t, taken); fresh.AssigneeUsername() != "hana" || candidates(fresh) != "agus,hana" {
		t.Errorf("the task hana took is held by %q and offered to %q; want hana, unchanged", fresh.AssigneeUsername(), candidates(fresh))
	}
}
