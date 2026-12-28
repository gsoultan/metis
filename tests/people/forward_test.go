package people_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

func (w world) forward(t *testing.T, token string, task entities.Task, body map[string]any) (int, string) {
	t.Helper()
	return w.do(t, http.MethodPost, "/api/v1/tasks/"+task.ID.String()+"/forward", token, body)
}

func offeredNames(task entities.Task) (people, units []string) {
	for _, u := range task.CandidateUsers {
		people = append(people, u.Username)
	}
	for _, g := range task.CandidateGroups {
		units = append(units, g.Name)
	}
	return people, units
}

// TestForwardingATaskToSeveralPeople: an administrator offers a task to
// several people and units at once, in place of whoever had it, with a
// reason; any of them may then claim it. A forward naming anybody who could
// not take the task is refused whole, and leaves the task as it was.
func TestForwardingATaskToSeveralPeople(t *testing.T) {
	w := newWorld(t)
	w.seedPerson(t, "ha", "ha@example.com")
	w.seedPerson(t, "ib", "ib@example.com")
	task := w.startTask(t, w.project, "held-by-ada", entities.Node{Assignee: "ada"})

	for name, body := range map[string]map[string]any{
		"no reason":     {"people": []string{"ha"}},
		"nobody":        {"reason": "Ada resigned"},
		"a stranger":    {"people": []string{"ha", "ghost"}, "reason": "Ada resigned"},
		"an empty unit": {"units": []string{"no-such-unit"}, "reason": "Ada resigned"},
	} {
		if code, raw := w.forward(t, w.userToken, task, body); code != http.StatusBadRequest {
			t.Errorf("forward to %s: %d %s, want 400", name, code, raw)
		}
	}
	if who, _ := w.holder(t, task.ID); who != "ada" {
		t.Fatalf("a refused forward moved the task to %q", who)
	}

	// Somebody who is not an administrator may not forward, even the holder.
	if code, raw := w.forward(t, w.tokenFor(t, "ada"), task, map[string]any{"people": []string{"ha"}, "reason": "I am leaving"}); code != http.StatusForbidden {
		t.Errorf("a forward by a non-administrator: %d %s, want 403", code, raw)
	}

	code, raw := w.forward(t, w.userToken, task, map[string]any{"people": []string{"ha", "ib", "ha"}, "reason": "Ada resigned"})
	if code != http.StatusOK {
		t.Fatalf("forward to ha and ib: %d %s", code, raw)
	}
	fresh, err := w.svc.GetTask(entities.WithTenantContext(t.Context(), w.tenant(t)), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	people, units := offeredNames(fresh)
	if fresh.AssigneeUsername() != "" || fresh.Status != entities.TaskUnclaimed || !slices.Equal(people, []string{"ha", "ib"}) || len(units) != 0 {
		t.Fatalf("after the forward: held by %q (%s), offered to %v %v; want nobody, offered to ha and ib",
			fresh.AssigneeUsername(), fresh.Status, people, units)
	}
	w.claim(t, fresh, "ib")
	if who, _ := w.holder(t, task.ID); who != "ib" {
		t.Errorf("ib claimed the forwarded task, but it is held by %q", who)
	}
}

// TestDeactivatingSomebodyForwardsTheirWork: deactivating a person can
// forward everything waiting on them, held or offered to them alone, to
// several people at once.
func TestDeactivatingSomebodyForwardsTheirWork(t *testing.T) {
	w := newWorld(t)
	jo := w.seedPerson(t, "jo", "jo@example.com")
	w.seedPerson(t, "ka", "ka@example.com")
	w.seedPerson(t, "li", "li@example.com")
	held := w.startTask(t, w.project, "held-by-jo", entities.Node{Assignee: "jo"})
	offered := w.startTask(t, w.project, "offered-to-jo", entities.Node{CandidateUsers: []*entities.User{{Username: "jo"}}})

	if code, _ := w.setActive(t, jo, map[string]any{"active": false, "work": map[string]any{"do": "forward", "reason": "Jo resigned"}}); code != http.StatusBadRequest {
		t.Fatalf("a forward to nobody: %d, want 400", code)
	}
	code, reply := w.setActive(t, jo, map[string]any{"active": false, "work": map[string]any{
		"do": "forward", "people": []string{"ka", "li"}, "reason": "Jo resigned",
	}})
	if code != http.StatusOK || reply.Result.Moved != 2 || len(reply.Result.Kept) != 0 {
		t.Fatalf("deactivate jo, forwarding: %d %+v, want both tasks moved", code, reply)
	}
	for _, task := range []entities.Task{held, offered} {
		fresh, err := w.svc.GetTask(entities.WithTenantContext(t.Context(), w.tenant(t)), task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if people, _ := offeredNames(fresh); fresh.AssigneeUsername() != "" || !slices.Equal(people, []string{"ka", "li"}) {
			t.Errorf("%s: held by %q, offered to %v; want ka and li", task.Name, fresh.AssigneeUsername(), people)
		}
	}
	if _, stranded := w.stranded(t, w.userToken); len(stranded) != 0 {
		t.Errorf("stranded after forwarding jo's work: %+v", stranded)
	}
}
