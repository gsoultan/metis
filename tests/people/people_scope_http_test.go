package people_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
)

func (w world) peopleScope(t *testing.T, project uuid.UUID) entities.PeopleScope {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/participants/scope?project_id="+project.String(), w.userToken, nil)
	var out struct {
		Scope entities.PeopleScope `json:"scope"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("read the scope: %d %s", code, raw)
	}
	return out.Scope
}

func (w world) setPeopleScope(t *testing.T, project uuid.UUID, dryRun bool, scope any) (int, entities.PeopleScopeImpact, string) {
	t.Helper()
	path := "/api/v1/participants/scope?project_id=" + project.String()
	if dryRun {
		path += "&dry_run=true"
	}
	code, raw := w.do(t, http.MethodPut, path, w.userToken, scope)
	var impact entities.PeopleScopeImpact
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &impact); err != nil {
			t.Fatalf("read %s: %v", raw, err)
		}
	}
	return code, impact, raw
}

// TestAnAdministratorSeesWhatAScopeChangeDoesBeforeMakingIt: who a project
// can give work to is read and set over the API. A dry run says who would be
// let in and left out, and how many open tasks those left out hold, and
// changes nothing; the same change made reports the same numbers.
func TestAnAdministratorSeesWhatAScopeChangeDoesBeforeMakingIt(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	bo := w.seedPerson(t, "bo", "bo@example.com")
	w.startTask(t, w.project, "held-by-bo", entities.Node{Assignee: "bo"})
	hiring := w.newProject(t, w.org, "Hiring")
	cy := w.personIn(t, hiring, "cy")

	scope := w.peopleScope(t, w.project)
	if scope.Mode != entities.PeopleScopePicked || !slices.Contains(scope.People, ada) || !slices.Contains(scope.People, bo) {
		t.Fatalf("a project's scope = %+v, want picked with ada and bo", scope)
	}

	t.Run("a dry run reports and changes nothing", func(t *testing.T) {
		code, impact, raw := w.setPeopleScope(t, w.project, true, map[string]any{"mode": "picked", "people": []uuid.UUID{ada, cy, cy}})
		if code != http.StatusOK || impact.Applied || impact.Added != 1 || impact.LeftOutCount != 1 || impact.OpenTasks != 1 ||
			len(impact.LeftOut) != 1 || impact.LeftOut[0].Username != "bo" {
			t.Fatalf("dry run: %d %s, want cy added, bo left out with one open task, nothing applied", code, raw)
		}
		if got := w.usernamesIn(t, w.project); !slices.Contains(got, "bo") || slices.Contains(got, "cy") {
			t.Fatalf("a dry run changed the project: %v", got)
		}
	})

	t.Run("the change made reports what it did", func(t *testing.T) {
		code, impact, raw := w.setPeopleScope(t, w.project, false, map[string]any{"mode": "picked", "people": []uuid.UUID{ada, cy}})
		if code != http.StatusOK || !impact.Applied || impact.Added != 1 || impact.LeftOutCount != 1 || impact.OpenTasks != 1 {
			t.Fatalf("set: %d %s", code, raw)
		}
		if got := w.usernamesIn(t, w.project); slices.Contains(got, "bo") || !slices.Contains(got, "cy") {
			t.Fatalf("after the change: %v, want cy in and bo out", got)
		}
	})

	t.Run("everyone lets the whole organization in", func(t *testing.T) {
		code, impact, raw := w.setPeopleScope(t, w.project, false, map[string]any{"mode": "everyone"})
		if code != http.StatusOK || impact.Added != 1 || impact.LeftOutCount != 0 {
			t.Fatalf("everyone: %d %s, want bo back and nobody left out", code, raw)
		}
	})

	t.Run("an unknown mode is refused", func(t *testing.T) {
		if code, _, raw := w.setPeopleScope(t, w.project, false, map[string]any{"mode": "all"}); code != http.StatusBadRequest {
			t.Fatalf("mode all: %d %s, want 400", code, raw)
		}
	})

	t.Run("another organization's people and groups are refused", func(t *testing.T) {
		elsewhere := uuid.Must(uuid.NewV7())
		if err := w.repo.Organization().Create(entities.WithSystemContext(t.Context()), models.OrganizationModel{
			Base: models.Base{ID: models.UUID(elsewhere)}, Name: "Elsewhere",
		}); err != nil {
			t.Fatal(err)
		}
		foreign := w.newProject(t, elsewhere, "Foreign")
		eve := w.personIn(t, foreign, "eve")
		if code, _, raw := w.setPeopleScope(t, w.project, true, map[string]any{"mode": "picked", "people": []uuid.UUID{eve}}); code != http.StatusBadRequest {
			t.Fatalf("picking eve: %d %s, want 400", code, raw)
		}
		var group uuid.UUID
		if err := w.conn.Main().QueryRow(t.Context(),
			"INSERT INTO workflow_groups (project_id, organization_id, name) VALUES ($1, $2, 'theirs') RETURNING id", foreign, elsewhere).Scan(&group); err != nil {
			t.Fatal(err)
		}
		if code, _, raw := w.setPeopleScope(t, w.project, true, map[string]any{"mode": "groups", "groups": []uuid.UUID{group}}); code != http.StatusBadRequest {
			t.Fatalf("choosing their group: %d %s, want 400", code, raw)
		}
	})

	t.Run("another organization's project is not found", func(t *testing.T) {
		elsewhere := uuid.Must(uuid.NewV7())
		if err := w.repo.Organization().Create(entities.WithSystemContext(t.Context()), models.OrganizationModel{
			Base: models.Base{ID: models.UUID(elsewhere)}, Name: "Elsewhere Too",
		}); err != nil {
			t.Fatal(err)
		}
		foreign := w.newProject(t, elsewhere, "Not Yours")
		code, raw := w.do(t, http.MethodGet, "/api/v1/participants/scope?project_id="+foreign.String(), w.userToken, nil)
		if code == http.StatusOK {
			t.Fatalf("read another organization's scope: %d %s", code, raw)
		}
	})
}
