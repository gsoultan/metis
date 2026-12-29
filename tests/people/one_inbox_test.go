package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// reasonsIn lists a project's tasks for the person and returns why each is
// theirs, by task id.
func (w world) reasonsIn(t *testing.T, token string, project uuid.UUID) map[string]entities.TaskReason {
	t.Helper()
	path := "/api/v1/people/tasks"
	if project != uuid.Nil {
		path += "?project_id=" + project.String()
	}
	code, raw := w.do(t, http.MethodGet, path, token, nil)
	var out struct {
		Because map[string]entities.TaskReason `json:"because"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list the person's tasks in %s: %d %s", project, code, raw)
	}
	return out.Because
}

// TestOneInboxSaysWhyEachTaskIsTheirsAndWhereEachOrganizationWrites: ada is
// shared with Globex, which records its own address for her and makes her
// head of its board. Her inbox says a Globex task is hers as Chair of the
// Board, and her own task is hers by name; each organization's project
// carries the address its mail goes to, and Globex's task link is sent there.
func TestOneInboxSaysWhyEachTaskIsTheirsAndWhereEachOrganizationWrites(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	token := w.signIn(t)

	globex, globexProject, globexAdmin := w.otherOrganization(t, "Globex", "gina")
	var board uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"INSERT INTO workflow_groups (organization_id, name, kind) VALUES ($1, 'Board of Commissioners', 'Board') RETURNING id", globex).Scan(&board); err != nil {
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
	if code, raw := w.do(t, http.MethodPost, sharesPath(globex, "/"+shared.Share.ID.String()+"/accept"), globexAdmin, nil); code != http.StatusOK {
		t.Fatalf("globex accepts: %d %s", code, raw)
	}
	if code, raw := w.do(t, http.MethodPut, "/api/v1/organizations/"+globex.String()+"/people-groups/"+board.String()+"/members/"+ada.String(),
		globexAdmin, map[string]any{"role": "head", "title": "Chair"}); code != http.StatusOK {
		t.Fatalf("globex makes ada head of its board: %d %s", code, raw)
	}
	if code, _, raw := w.setScopeAs(t, globexAdmin, globexProject, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}}); code != http.StatusOK {
		t.Fatalf("globex picks ada: %d %s", code, raw)
	}
	boardTask := w.startTaskIn(t, globex, globexProject, "board", entities.Node{CandidateGroups: []*entities.Group{{Name: "Board of Commissioners"}}})
	ownTask := w.startTask(t, w.project, "own", entities.Node{Assignee: "ada"})

	t.Run("each task says why it is hers", func(t *testing.T) {
		globexReason := w.reasonsIn(t, token, globexProject)[boardTask.ID.String()]
		if globexReason.ByName || len(globexReason.Positions) != 1 {
			t.Fatalf("why globex's task is ada's = %+v, want her board position", globexReason)
		}
		got := globexReason.Positions[0]
		if got.GroupID != board || got.GroupName != "Board of Commissioners" || got.Kind != "Board" || !got.Head || got.Title != "Chair" {
			t.Fatalf("ada's position = %+v, want head of the board, Chair", got)
		}
		if own := w.reasonsIn(t, token, uuid.Nil)[ownTask.ID.String()]; !own.ByName || len(own.Positions) != 0 {
			t.Fatalf("why her own task is ada's = %+v, want by name", own)
		}
	})

	t.Run("each organization writes to her where it recorded", func(t *testing.T) {
		if got := w.personProjects(t, token)["Globex project"].Email; got != "ada@example.com" {
			t.Fatalf("globex's address for ada before it recorded one = %q, want her own", got)
		}
		if _, err := w.conn.Main().Exec(t.Context(),
			"UPDATE person_shares SET email = 'ada@globex.test' WHERE id = $1", []any{shared.Share.ID}); err != nil {
			t.Fatal(err)
		}
		projects := w.personProjects(t, token)
		if got := projects["Globex project"].Email; got != "ada@globex.test" {
			t.Fatalf("globex's address for ada = %q, want the one it recorded", got)
		}
		if got := projects["Purchase Approval"].Email; got != "ada@example.com" {
			t.Fatalf("her home's address for ada = %q, want her own", got)
		}
		ctx := entities.WithTenantContext(t.Context(), entities.TenantContext{TenantID: globex.String()})
		issued, err := w.svc.IssueTaskLinks(ctx, boardTask.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(issued) != 1 || issued[0].Person.Username != "ada" || issued[0].Person.Email != "ada@globex.test" {
			t.Fatalf("globex's task link went to %+v, want ada at ada@globex.test", issued)
		}
	})
}
