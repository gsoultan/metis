package people_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

func (w world) setGroups(t *testing.T, token string, person uuid.UUID, body any) (int, entities.GroupsChange, string) {
	t.Helper()
	code, raw := w.do(t, http.MethodPut, "/api/v1/participants/"+person.String()+"/groups?project_id="+w.project.String(), token, body)
	var change entities.GroupsChange
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &change); err != nil {
			t.Fatalf("read %s: %v", raw, err)
		}
	}
	return code, change, raw
}

// teamsOf reads a person's teams the way the People page does: from the
// directory list, whole and paged.
func (w world) teamsOf(t *testing.T, username string) []string {
	t.Helper()
	var whole, paged []string
	for _, query := range []string{"", "&page=1&page_size=50"} {
		code, raw := w.do(t, http.MethodGet, "/api/v1/participants?project_id="+w.project.String()+query, w.userToken, nil)
		if code != http.StatusOK {
			t.Fatalf("list the directory: %d %s", code, raw)
		}
		var out struct {
			Participants []entities.WorkflowUser `json:"participants"`
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(out.Participants, func(p entities.WorkflowUser) bool { return p.Username == username })
		if i < 0 {
			t.Fatalf("no %s in %s", username, raw)
		}
		if query == "" {
			whole = out.Participants[i].Groups
		} else {
			paged = out.Participants[i].Groups
		}
	}
	if !slices.Equal(whole, paged) {
		t.Fatalf("%s's teams: %v in the whole list, %v in a page", username, whole, paged)
	}
	return whole
}

// TestAPersonCanBeInSeveralTeamsAndTheirTeamsCanBeChanged: the directory
// lists every team somebody is in, and a designer sets them by hand. A team
// named for the first time is created, a team left out is left, and a task
// offered to a team reaches whoever is in it now.
func TestAPersonCanBeInSeveralTeamsAndTheirTeamsCanBeChanged(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	w.seedGroup(t, "finance", ada)
	w.seedGroup(t, "approvers", ada)
	w.seedPerson(t, "bo", "bo@example.com")

	if got := w.teamsOf(t, "ada"); !slices.Equal(got, []string{"approvers", "finance"}) {
		t.Fatalf("ada's teams = %v, want approvers and finance", got)
	}
	if got := w.teamsOf(t, "bo"); len(got) != 0 {
		t.Fatalf("bo's teams = %v, want none", got)
	}

	code, change, raw := w.setGroups(t, w.userToken, ada, map[string]any{"groups": []string{" night-shift ", "finance", "finance"}})
	if code != http.StatusOK || !slices.Equal(change.Groups, []string{"finance", "night-shift"}) || change.Created != 1 {
		t.Fatalf("set ada's teams: %d %s, want finance and night-shift with one team created", code, raw)
	}
	if got := w.teamsOf(t, "ada"); !slices.Equal(got, []string{"finance", "night-shift"}) {
		t.Fatalf("ada's teams after the change = %v", got)
	}
	// The team she left still exists, for whoever else is in it.
	groups, err := w.svc.ListWorkflowGroups(entities.WithTenantContext(t.Context(), w.tenant(t)), w.project)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(groups, func(g entities.WorkflowGroup) bool { return g.Name == "approvers" }) {
		t.Errorf("taking ada out of approvers removed the team: %+v", groups)
	}

	// A task offered to the new team reaches her; one offered to the team
	// she left does not.
	nightly := w.startTask(t, w.project, "nightly", entities.Node{CandidateGroups: []*entities.Group{{Name: "night-shift"}}})
	approval := w.startTask(t, w.project, "approval", entities.Node{CandidateGroups: []*entities.Group{{Name: "approvers"}}})
	token := w.signIn(t)
	_, body := w.do(t, http.MethodGet, "/api/v1/people/tasks", token, nil)
	if ids := listed(t, body); !ids[nightly.ID] || ids[approval.ID] {
		t.Fatalf("ada's tasks %s: want the night-shift task and not the approvers one", body)
	}

	// An empty list is no teams.
	if code, _, raw := w.setGroups(t, w.userToken, ada, map[string]any{"groups": []string{}}); code != http.StatusOK {
		t.Fatalf("take ada out of every team: %d %s", code, raw)
	}
	if got := w.teamsOf(t, "ada"); len(got) != 0 {
		t.Fatalf("ada's teams after clearing = %v", got)
	}
}

// TestSettingTeamsRefusesWhatItCannotTrust: a body that names no list, a
// blank name, a person of another project, and a People token are refused,
// and none of them changes anybody's teams.
func TestSettingTeamsRefusesWhatItCannotTrust(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	w.seedGroup(t, "finance", ada)

	for name, body := range map[string]any{
		"no list":    map[string]any{},
		"a blank":    map[string]any{"groups": []string{"finance", "  "}},
		"not a list": map[string]any{"groups": "finance"},
	} {
		if code, _, raw := w.setGroups(t, w.userToken, ada, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, code, raw)
		}
	}

	// Another project's person, named under this project.
	system := entities.WithSystemContext(t.Context())
	other, err := w.svc.CreateProject(entities.WithTenantContext(system, w.tenant(t)), w.org, "Leave Requests", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pg.NewWorkflowUserRepository(w.conn).Upsert(system, entities.WorkflowUser{
		Project: &entities.Project{ID: other.ID}, Username: "cy", Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	var cy uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"SELECT id FROM workflow_users WHERE project_id = $1 AND username = 'cy'", other.ID).Scan(&cy); err != nil {
		t.Fatal(err)
	}
	if code, _, raw := w.setGroups(t, w.userToken, cy, map[string]any{"groups": []string{"finance"}}); code != http.StatusNotFound {
		t.Errorf("another project's person: %d %s, want 404", code, raw)
	}

	// A person cannot put themselves in a team.
	if code, _, raw := w.setGroups(t, w.signIn(t), ada, map[string]any{"groups": []string{"finance", "payroll"}}); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Errorf("a People token: %d %s, want 401 or 403", code, raw)
	}

	if got := w.teamsOf(t, "ada"); !slices.Equal(got, []string{"finance"}) {
		t.Errorf("ada's teams after refused requests = %v, want finance only", got)
	}
}
