package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func (w world) personProjects(t *testing.T, token string) map[string]entities.PersonProject {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/people/projects", token, nil)
	var out struct {
		Projects []entities.PersonProject `json:"projects"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list ada's projects: %d %s", code, raw)
	}
	byName := map[string]entities.PersonProject{}
	for _, p := range out.Projects {
		byName[p.Name] = p
	}
	return byName
}

func (w world) tasksIn(t *testing.T, token string, project uuid.UUID) (int, map[uuid.UUID]bool) {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/people/tasks?project_id="+project.String(), token, nil)
	if code != http.StatusOK {
		return code, nil
	}
	return code, listed(t, raw)
}

// TestOneSignInSeesTheWorkOfEveryProjectThatGivesItThem: ada signs in to her
// home project and sees, project by project, the work of every project that
// picked her, in her organization and in one she is shared with. A project
// that did not pick her, and a group of the same name in another
// organization, offer her nothing.
func TestOneSignInSeesTheWorkOfEveryProjectThatGivesItThem(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	token := w.signIn(t)
	tenant := entities.WithTenantContext(entities.WithSystemContext(t.Context()), w.tenant(t))
	leave, err := w.svc.CreateProject(tenant, w.org, "Leave Requests", "")
	if err != nil {
		t.Fatal(err)
	}
	leaveTask := w.startTask(t, leave.ID, "leave", entities.Node{Assignee: "ada"})

	t.Run("a project that did not pick her shows nothing", func(t *testing.T) {
		projects := w.personProjects(t, token)
		if len(projects) != 1 || !projects["Purchase Approval"].Home {
			t.Fatalf("ada's projects = %+v, want her home only", projects)
		}
		if code, _ := w.tasksIn(t, token, leave.ID); code != http.StatusNotFound {
			t.Fatalf("ada listed leave requests' tasks: %d, want 404", code)
		}
		if code, raw := w.do(t, http.MethodGet, "/api/v1/people/tasks/"+leaveTask.ID.String(), token, nil); code != http.StatusNotFound {
			t.Fatalf("ada read leave requests' task: %d %s, want 404", code, raw)
		}
	})

	t.Run("once it picks her, its work is hers", func(t *testing.T) {
		if code, _, raw := w.setPeopleScope(t, leave.ID, false, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}}); code != http.StatusOK {
			t.Fatalf("leave requests picks ada: %d %s", code, raw)
		}
		if got := w.personProjects(t, token)["Leave Requests"]; got.Open != 1 || got.Home {
			t.Fatalf("leave requests for ada = %+v, want one open task", got)
		}
		if code, ids := w.tasksIn(t, token, leave.ID); code != http.StatusOK || !ids[leaveTask.ID] {
			t.Fatalf("ada lists leave requests' tasks: %d %v", code, ids)
		}
		if code, raw := w.do(t, http.MethodPost, "/api/v1/people/tasks/"+leaveTask.ID.String()+"/complete", token,
			map[string]any{"variables": map[string]any{"approved": true}}); code != http.StatusOK {
			t.Fatalf("ada completes leave requests' task: %d %s", code, raw)
		}
		// Her home list is still her home's.
		if _, ids := w.tasksIn(t, token, uuid.Nil); ids[leaveTask.ID] {
			t.Fatal("leave requests' task is in her home list")
		}
	})

	globex, globexProject, globexAdmin := w.otherOrganization(t, "Globex", "gina")
	var board uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"INSERT INTO workflow_groups (organization_id, name) VALUES ($1, 'Board') RETURNING id", globex).Scan(&board); err != nil {
		t.Fatal(err)
	}
	// Acme has a Board too, without ada in it.
	if err := w.conn.Main().QueryRow(t.Context(),
		"INSERT INTO workflow_groups (organization_id, name) VALUES ($1, 'Board') RETURNING id", w.org).Scan(new(uuid.UUID)); err != nil {
		t.Fatal(err)
	}
	code, raw := w.do(t, http.MethodPost, "/api/v1/organizations/"+w.org.String()+"/people/"+ada.String()+"/shares", w.userToken,
		map[string]any{"organization_id": globex})
	var shared struct {
		Share entities.PersonShare `json:"share"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &shared) != nil {
		t.Fatalf("share ada: %d %s", code, raw)
	}
	globexTask := w.startTaskIn(t, globex, globexProject, "board", entities.Node{CandidateGroups: []*entities.Group{{Name: "Board"}}})
	acmeBoardTask := w.startTask(t, w.project, "acme-board", entities.Node{CandidateGroups: []*entities.Group{{Name: "Board"}}})

	t.Run("nothing of Globex's before it accepts and picks her", func(t *testing.T) {
		if _, ok := w.personProjects(t, token)["Globex project"]; ok {
			t.Fatal("ada sees globex's project before globex accepted her")
		}
		if code, raw := w.do(t, http.MethodGet, "/api/v1/people/tasks/"+globexTask.ID.String(), token, nil); code != http.StatusNotFound {
			t.Fatalf("ada read globex's task: %d %s, want 404", code, raw)
		}
	})

	if code, raw := w.do(t, http.MethodPost, sharesPath(globex, "/"+shared.Share.ID.String()+"/accept"), globexAdmin, nil); code != http.StatusOK {
		t.Fatalf("globex accepts: %d %s", code, raw)
	}
	if code, raw := w.do(t, http.MethodPut, "/api/v1/organizations/"+globex.String()+"/people-groups/"+board.String()+"/members/"+ada.String(),
		globexAdmin, map[string]any{"role": "member"}); code != http.StatusOK {
		t.Fatalf("globex puts ada on its board: %d %s", code, raw)
	}
	if code, _, raw := w.setScopeAs(t, globexAdmin, globexProject, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}}); code != http.StatusOK {
		t.Fatalf("globex picks ada: %d %s", code, raw)
	}

	t.Run("Globex's work reaches her through Globex's groups only", func(t *testing.T) {
		got, ok := w.personProjects(t, token)["Globex project"]
		if !ok || got.Organization.ID != globex || got.Open != 1 {
			t.Fatalf("globex's project for ada = %+v, want one open task", got)
		}
		if code, ids := w.tasksIn(t, token, globexProject); code != http.StatusOK || !ids[globexTask.ID] {
			t.Fatalf("ada lists globex's tasks: %d %v", code, ids)
		}
		// Acme's Board is not Globex's: being on one offers her nothing of the other.
		if _, ids := w.tasksIn(t, token, uuid.Nil); ids[acmeBoardTask.ID] {
			t.Fatal("acme's board task was offered to ada for being on globex's board")
		}
		if code, raw := w.do(t, http.MethodPost, "/api/v1/people/tasks/"+globexTask.ID.String()+"/claim", token, nil); code != http.StatusOK {
			t.Fatalf("ada claims globex's task: %d %s", code, raw)
		}
	})

	t.Run("ending the share ends her reach", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodDelete, sharesPath(w.org, "/"+shared.Share.ID.String()), w.userToken, nil); code != http.StatusOK {
			t.Fatalf("acme ends the share: %d %s", code, raw)
		}
		if _, ok := w.personProjects(t, token)["Globex project"]; ok {
			t.Fatal("globex's project is still ada's")
		}
		if code, raw := w.do(t, http.MethodGet, "/api/v1/people/tasks/"+globexTask.ID.String(), token, nil); code != http.StatusNotFound {
			t.Fatalf("ada read globex's task after the share ended: %d %s, want 404", code, raw)
		}
	})
}
