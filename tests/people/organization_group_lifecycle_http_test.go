package people_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// TestAnOrganizationMakesAndDeletesItsOwnGroups: a group can be made for the
// whole organization, with no project, and every project of it can name the
// group. A name any group of the organization has is refused, and a group a
// project or a waiting task still depends on cannot be deleted.
func TestAnOrganizationMakesAndDeletesItsOwnGroups(t *testing.T) {
	w := newWorld(t)
	sales := w.newProject(t, w.org, "Sales")
	ada := w.personID(t, "ada")
	finance := w.newOrgGroup(t, "Finance")
	system := entities.WithSystemContext(t.Context())

	create := func(t *testing.T, body map[string]any) (int, entities.OrganizationGroup, string) {
		t.Helper()
		code, raw := w.do(t, http.MethodPost, w.orgGroupsPath(""), w.userToken, body)
		var out struct {
			Group entities.OrganizationGroup `json:"group"`
		}
		_ = json.Unmarshal([]byte(raw), &out)
		return code, out.Group, raw
	}

	code, board, raw := create(t, map[string]any{"name": " Board ", "kind": "Division"})
	if code != http.StatusOK || board.Name != "Board" || board.Kind != "Division" || board.ProjectID != nil {
		t.Fatalf("create board: %d %s, want a Division with no project", code, raw)
	}
	code, audit, raw := create(t, map[string]any{"name": "Audit", "parent_id": board.ID})
	if code != http.StatusOK || audit.ParentID == nil || *audit.ParentID != board.ID {
		t.Fatalf("create audit inside board: %d %s", code, raw)
	}

	t.Run("every project of the organization can name it", func(t *testing.T) {
		for _, project := range []struct {
			name string
			id   [16]byte
		}{{"own", w.project}, {"sales", sales}} {
			got, isNew, err := pg.NewWorkflowUserRepository(w.conn).EnsureGroup(system, project.id, "Board")
			if err != nil || isNew || got.ID != board.ID {
				t.Fatalf("%s project naming Board: %+v new=%v err=%v, want the organization's group", project.name, got, isNew, err)
			}
		}
	})

	t.Run("a name the organization already has is refused", func(t *testing.T) {
		for _, name := range []string{"Board", "Finance", ""} {
			if code, _, raw := create(t, map[string]any{"name": name}); code != http.StatusBadRequest {
				t.Fatalf("create %q: %d %s, want 400", name, code, raw)
			}
		}
	})

	t.Run("a group a project gives work to is not deleted", func(t *testing.T) {
		w.exec(t, "INSERT INTO project_people_groups (project_id, workflow_group_id) VALUES ($1, $2)", sales, board.ID)
		if code, raw := w.do(t, http.MethodDelete, w.orgGroupsPath("/"+board.ID.String()), w.userToken, nil); code != http.StatusBadRequest || !strings.Contains(raw, "people scope") {
			t.Fatalf("delete board in a project's scope: %d %s, want 400", code, raw)
		}
		w.exec(t, "DELETE FROM project_people_groups WHERE project_id = $1", sales)
	})

	t.Run("a group a waiting task is offered to is not deleted", func(t *testing.T) {
		w.startTask(t, w.project, "for-finance", entities.Node{CandidateGroups: []*entities.Group{{Name: "Finance"}}})
		if code, raw := w.do(t, http.MethodDelete, w.orgGroupsPath("/"+finance.String()), w.userToken, nil); code != http.StatusBadRequest || !strings.Contains(raw, "waiting to be claimed") {
			t.Fatalf("delete finance with a waiting task: %d %s, want 400 naming the waiting task", code, raw)
		}
	})

	t.Run("deleting moves the groups inside it up and ends its memberships", func(t *testing.T) {
		w.exec(t, "INSERT INTO workflow_group_memberships (workflow_group_id, workflow_user_id) VALUES ($1, $2)", board.ID, ada)
		if code, raw := w.do(t, http.MethodDelete, w.orgGroupsPath("/"+board.ID.String()), w.userToken, nil); code != http.StatusOK {
			t.Fatalf("delete board: %d %s", code, raw)
		}
		groups := w.orgGroups(t)
		if _, still := groups["Board"]; still {
			t.Fatal("board is still listed")
		}
		if got := groups["Audit"]; got.ParentID != nil {
			t.Fatalf("audit = %+v, want it moved to the top", got)
		}
		var n int
		if err := w.conn.Main().QueryRow(t.Context(),
			"SELECT count(*) FROM workflow_group_memberships WHERE workflow_group_id = $1", board.ID).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d memberships of the deleted group remain (err %v)", n, err)
		}
	})

	t.Run("another organization's caller cannot make or delete them", func(t *testing.T) {
		other := "/api/v1/organizations/" + uuid.Must(uuid.NewV7()).String() + "/people-groups"
		if code, raw := w.do(t, http.MethodPost, other, w.userToken, map[string]any{"name": "Stray"}); code == http.StatusOK {
			t.Fatalf("create in an organization that is not the caller's: %d %s", code, raw)
		}
	})
}

// TestSettingAPersonsTeamsInOneProjectLeavesTheOthers: a person is the
// organization's, and a project setting their teams changes only the groups
// that project can name.
func TestSettingAPersonsTeamsInOneProjectLeavesTheOthers(t *testing.T) {
	w := newWorld(t)
	sales := w.newProject(t, w.org, "Sales")
	ada := w.personID(t, "ada")
	var theirs uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"INSERT INTO workflow_groups (project_id, organization_id, name) VALUES ($1, $2, 'closers') RETURNING id", sales, w.org).Scan(&theirs); err != nil {
		t.Fatal(err)
	}
	w.exec(t, "INSERT INTO workflow_group_memberships (workflow_group_id, workflow_user_id) VALUES ($1, $2)", theirs, ada)

	if _, err := pg.NewWorkflowUserRepository(w.conn).SetGroups(entities.WithSystemContext(t.Context()), w.project, ada, []string{"reviewers"}); err != nil {
		t.Fatalf("set ada's teams: %v", err)
	}
	var n int
	if err := w.conn.Main().QueryRow(t.Context(),
		"SELECT count(*) FROM workflow_group_memberships WHERE workflow_group_id = $1 AND workflow_user_id = $2", theirs, ada).Scan(&n); err != nil || n != 1 {
		t.Fatalf("ada's team in another project: %d memberships (err %v), want it kept", n, err)
	}
}
