package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
)

// offerAgain asks for a task to be offered to whoever its step's rule finds
// now, with reason.
func (w world) offerAgain(t *testing.T, task entities.Task, reason string) (int, string) {
	t.Helper()
	body := map[string]any{}
	if reason != "" {
		body["reason"] = reason
	}
	return w.do(t, http.MethodPost, "/api/v1/tasks/"+task.ID.String()+"/offer-again", w.userToken, body)
}

func (w world) task(t *testing.T, task entities.Task) entities.Task {
	t.Helper()
	fresh, err := w.svc.GetTask(entities.WithTenantContext(t.Context(), w.tenant(t)), task.ID)
	if err != nil {
		t.Fatalf("read task %s: %v", task.ID, err)
	}
	return fresh
}

func (w world) claim(t *testing.T, task entities.Task, username string) {
	t.Helper()
	if err := w.svc.ClaimTask(entities.WithTenantContext(t.Context(), w.tenant(t)), task.ID, username); err != nil {
		t.Fatalf("%s claims %s: %v", username, task.Name, err)
	}
}

// A task already offered by a rule is offered again to whoever the rule finds
// now, after People changed: the holder lets go of it, and the move needs a
// reason.
func TestOfferingATaskAgain(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	if err := w.deployMatch(t, "again", rule(startersDepartment)); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	task := w.approval(t, "again", nil)
	if got := candidates(task); got != "agus,hana" {
		t.Fatalf("offered to %q; want agus and hana", got)
	}
	w.claim(t, task, "agus")

	if code, body := w.setFields(t, w.userToken, ids["tono"], map[string]string{"department": "Finance"}); code != http.StatusOK {
		t.Fatalf("move tono to Finance: %d %s", code, body)
	}
	if code, body := w.offerAgain(t, task, ""); code != http.StatusBadRequest {
		t.Fatalf("offering again with no reason: %d %s, want 400", code, body)
	}
	code, body := w.offerAgain(t, task, "tono joined Finance")
	if code != http.StatusOK {
		t.Fatalf("offer again: %d %s", code, body)
	}
	var reply struct {
		Outcome entities.MatchOutcome `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatalf("read %s: %v", body, err)
	}
	if len(reply.Outcome.Usernames) != 3 {
		t.Errorf("the reply says it went to %v; want agus, hana and tono", reply.Outcome.Usernames)
	}
	fresh := w.task(t, task)
	if fresh.AssigneeUsername() != "" {
		t.Errorf("agus still holds the task offered again")
	}
	if got := candidates(fresh); got != "agus,hana,tono" {
		t.Errorf("offered again to %q; want agus, hana and tono", got)
	}

	plain := w.startTask(t, w.project, "plain", entities.Node{Assignee: "dana"})
	if code, body := w.offerAgain(t, plain, "no rule"); code != http.StatusBadRequest {
		t.Errorf("offering again a step with no rule: %d %s, want 400", code, body)
	}
}

// Deactivating somebody can offer each task they hold to whoever its rule
// finds now, which is no longer them.
func TestDeactivatingSomebodyOffersTheirWorkAgain(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	if err := w.deployMatch(t, "leaving", rule(startersDepartment)); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	task := w.approval(t, "leaving", nil)
	w.claim(t, task, "agus")

	code, reply := w.setActive(t, ids["agus"], map[string]any{"active": false, "work": map[string]any{"do": "offer_again", "reason": "agus left"}})
	if code != http.StatusOK || reply.Result.Moved != 1 || len(reply.Result.Kept) != 0 {
		t.Fatalf("deactivate agus offering his work again: %d %+v", code, reply)
	}
	fresh := w.task(t, task)
	if fresh.AssigneeUsername() != "" || candidates(fresh) != "hana" {
		t.Errorf("after agus left the task is held by %q and offered to %q; want nobody and hana", fresh.AssigneeUsername(), candidates(fresh))
	}
}

// Taking somebody out of a team can move the tasks they hold through that
// team, and only those.
func TestLeavingATeamMovesTheWorkFromIt(t *testing.T) {
	w := newWorld(t)
	bo := w.seedPerson(t, "bo", "bo@example.com")
	if code, _, raw := w.setGroups(t, w.userToken, bo, map[string]any{"groups": []string{"approvers", "payroll"}}); code != http.StatusOK {
		t.Fatalf("put bo in two teams: %d %s", code, raw)
	}
	viaApprovers := w.startTask(t, w.project, "via-approvers", entities.Node{Assignee: "bo", CandidateGroups: []*entities.Group{{Name: "approvers"}}})
	viaPayroll := w.startTask(t, w.project, "via-payroll", entities.Node{Assignee: "bo", CandidateGroups: []*entities.Group{{Name: "payroll"}}})

	body := map[string]any{"groups": []string{"payroll"}, "work": map[string]any{"do": "release"}}
	if code, _, raw := w.setGroups(t, w.userToken, bo, body); code != http.StatusBadRequest {
		t.Fatalf("moving work with no reason: %d %s, want 400", code, raw)
	}
	if got := w.teamsOf(t, "bo"); len(got) != 2 {
		t.Fatalf("a refused request changed bo's teams to %v", got)
	}

	body["work"] = map[string]any{"do": "release", "reason": "bo left approvers"}
	code, raw := w.do(t, http.MethodPut, "/api/v1/participants/"+bo.String()+"/groups?project_id="+w.project.String(), w.userToken, body)
	var reply struct {
		Groups   []string                 `json:"groups"`
		TeamWork *entities.TeamWorkResult `json:"team_work"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &reply) != nil || reply.TeamWork == nil || reply.TeamWork.Moved != 1 {
		t.Fatalf("take bo out of approvers releasing its work: %d %s", code, raw)
	}
	if holder, _ := w.holder(t, viaApprovers.ID); holder != "" {
		t.Errorf("the approvers task is still held by %q", holder)
	}
	if holder, _ := w.holder(t, viaPayroll.ID); holder != "bo" {
		t.Errorf("the payroll task is held by %q; it came another way and stays with bo", holder)
	}
}

// Moving a run onto a step that names its people by a rule, with its tasks
// rebuilt from the new version, offers the task to whoever the rule finds,
// not to nobody. Without rebuilding, the task keeps who it was for.
func TestMovingARunOntoARuleStep(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	old := w.startTask(t, w.project, "moving", entities.Node{Assignee: "dana"})

	sales := rule(entities.MatchCondition{Field: "department", Op: entities.MatchIs, Value: "Sales"})
	if err := w.deployMatch(t, "moving", sales); err != nil {
		t.Fatalf("deploy the new version: %v", err)
	}
	defs, err := w.svc.ListDefinitions(ctx, w.project)
	if err != nil {
		t.Fatal(err)
	}
	var from, to *entities.ProcessDefinition
	for _, d := range defs {
		if d.Key != "moving" {
			continue
		}
		if d.Version == 1 {
			from = d
		} else {
			to = d
		}
	}
	if from == nil || to == nil {
		t.Fatalf("the two versions of moving were not found: %+v", defs)
	}
	if err := w.svc.MigrateInstances(ctx, from.ID, to.ID, nil, servicecontracts.WithTasksRederived()); err != nil {
		t.Fatalf("move the run: %v", err)
	}
	fresh := w.task(t, old)
	if got := candidates(fresh); got != "sari,tono" {
		t.Errorf("the moved task is offered to %q; want sari and tono", got)
	}
	if fresh.AssigneeUsername() != "" {
		t.Errorf("the moved task is still held by %q", fresh.AssigneeUsername())
	}
}
