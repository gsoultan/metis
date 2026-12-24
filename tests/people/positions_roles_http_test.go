package people_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
)

func (w world) rolesPath(suffix string) string {
	return "/api/v1/organizations/" + w.org.String() + "/people-roles" + suffix
}

func (w world) place(t *testing.T, unit, person uuid.UUID, position map[string]any) {
	t.Helper()
	if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+unit.String()+"/members/"+person.String()), w.userToken, position); code != http.StatusOK {
		t.Fatalf("place %s in %s: %d %s", person, unit, code, raw)
	}
}

func (w world) newRole(t *testing.T, name string) entities.WorkflowRole {
	t.Helper()
	code, raw := w.do(t, http.MethodPost, w.rolesPath(""), w.userToken, map[string]any{"name": name})
	var out struct {
		Role entities.WorkflowRole `json:"role"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("make role %s: %d %s", name, code, raw)
	}
	return out.Role
}

func (w world) setRoles(t *testing.T, person uuid.UUID, roles ...string) (int, string) {
	t.Helper()
	return w.do(t, http.MethodPut, "/api/v1/organizations/"+w.org.String()+"/people/"+person.String()+"/roles", w.userToken,
		map[string]any{"roles": roles})
}

func (w world) orgPerson(t *testing.T, username string) entities.OrganizationPerson {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+w.org.String()+"/people?q="+username, w.userToken, nil)
	var out struct {
		People []entities.OrganizationPerson `json:"people"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list people: %d %s", code, raw)
	}
	for _, p := range out.People {
		if p.Username == username {
			return p
		}
	}
	t.Fatalf("%s is not listed: %s", username, raw)
	return entities.OrganizationPerson{}
}

// TestAPersonHoldsPositions: a person holds a position in each of several
// units, each with its own title and manager, one of them main; a person
// cannot report to themselves, nor to somebody outside the organization.
func TestAPersonHoldsPositions(t *testing.T) {
	w := newWorld(t)
	ada, agus := w.personID(t, "ada"), w.seedPerson(t, "agus", "agus@example.com")
	finance, payables := w.newOrgGroup(t, "Finance"), w.newOrgGroup(t, "Payables")

	w.place(t, finance, ada, map[string]any{"title": " Accountant ", "reports_to_id": agus, "main": true})
	w.place(t, payables, ada, map[string]any{"title": "Acting lead", "role": "head"})

	got := w.orgPerson(t, "ada")
	if len(got.Positions) != 2 {
		t.Fatalf("ada holds %+v, want two positions", got.Positions)
	}
	main, ok := entities.MainPosition(got.Positions)
	if !ok || main.GroupID != finance || main.Title != "Accountant" || main.ReportsTo == nil || main.ReportsTo.Username != "agus" || !main.Held {
		t.Fatalf("ada's main position = %+v, want Accountant in Finance reporting to agus", main)
	}

	t.Run("nobody reports to themselves", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+finance.String()+"/members/"+ada.String()), w.userToken,
			map[string]any{"reports_to_id": ada})
		if code != http.StatusBadRequest {
			t.Fatalf("ada reporting to ada: %d %s, want 400", code, raw)
		}
	})

	t.Run("a title too long, or an end before the start, is refused", func(t *testing.T) {
		long := make([]byte, entities.MaxPositionTitleLength+1)
		for i := range long {
			long[i] = 'a'
		}
		for name, body := range map[string]map[string]any{
			"long title":     {"title": string(long)},
			"ends too early": {"valid_from": "2026-06-01T00:00:00Z", "valid_until": "2026-05-01T00:00:00Z"},
		} {
			if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+finance.String()+"/members/"+ada.String()), w.userToken, body); code != http.StatusBadRequest {
				t.Errorf("%s: %d %s, want 400", name, code, raw)
			}
		}
	})

	t.Run("an ended position is listed but not held", func(t *testing.T) {
		ended := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
		w.place(t, payables, ada, map[string]any{"title": "Acting lead", "valid_until": ended})
		for _, p := range w.orgPerson(t, "ada").Positions {
			if p.GroupID == payables && p.Held {
				t.Fatalf("payables position = %+v, want ended", p)
			}
		}
	})

	t.Run("a manager from another organization is not found", func(t *testing.T) {
		elsewhere := uuid.Must(uuid.NewV7())
		if err := w.repo.Organization().Create(entities.WithSystemContext(t.Context()), models.OrganizationModel{
			Base: models.Base{ID: models.UUID(elsewhere)}, Name: "Elsewhere",
		}); err != nil {
			t.Fatal(err)
		}
		eve := w.personIn(t, w.newProject(t, elsewhere, "Foreign"), "eve")
		code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+finance.String()+"/members/"+ada.String()), w.userToken,
			map[string]any{"reports_to_id": eve})
		if code != http.StatusNotFound {
			t.Fatalf("ada reporting to eve: %d %s, want 404", code, raw)
		}
	})
}

// TestAnOrganizationsWorkRoles: roles are made once for the organization,
// a person holds several, an unknown or taken name is refused, deleting a
// role takes it from its holders, and none of it reaches another
// organization.
func TestAnOrganizationsWorkRoles(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	approver := w.newRole(t, "Approver")
	w.newRole(t, "Buyer")

	if code, raw := w.do(t, http.MethodPost, w.rolesPath(""), w.userToken, map[string]any{"name": " approver "}); code != http.StatusBadRequest {
		t.Fatalf("a second Approver: %d %s, want 400", code, raw)
	}
	if code, raw := w.setRoles(t, ada, "Approver", "Buyer", "Approver"); code != http.StatusOK {
		t.Fatalf("give ada two roles: %d %s", code, raw)
	}
	if got := w.orgPerson(t, "ada").Roles; !slices.Equal(got, []string{"Approver", "Buyer"}) {
		t.Fatalf("ada's roles = %v, want Approver and Buyer", got)
	}
	if code, raw := w.setRoles(t, ada, "Auditor"); code != http.StatusBadRequest {
		t.Fatalf("an unknown role: %d %s, want 400", code, raw)
	}

	code, raw := w.do(t, http.MethodGet, w.rolesPath(""), w.userToken, nil)
	var listed struct {
		Roles []entities.WorkflowRole `json:"roles"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &listed) != nil || len(listed.Roles) != 2 {
		t.Fatalf("list roles: %d %s", code, raw)
	}
	for _, r := range listed.Roles {
		if r.Holders != 1 {
			t.Errorf("%s has %d holders, want 1", r.Name, r.Holders)
		}
	}

	if code, raw := w.do(t, http.MethodPatch, w.rolesPath("/"+approver.ID.String()), w.userToken, map[string]any{"name": "Approver (finance)"}); code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, raw)
	}
	if code, raw := w.do(t, http.MethodDelete, w.rolesPath("/"+approver.ID.String()), w.userToken, nil); code != http.StatusOK {
		t.Fatalf("delete: %d %s", code, raw)
	}
	if got := w.orgPerson(t, "ada").Roles; !slices.Equal(got, []string{"Buyer"}) {
		t.Fatalf("after the delete ada holds %v, want Buyer", got)
	}

	elsewhere := uuid.Must(uuid.NewV7())
	if code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+elsewhere.String()+"/people-roles", w.userToken, nil); code == http.StatusOK {
		t.Fatalf("listed another organization's roles: %d %s", code, raw)
	}
}

// TestWhoDoesThisReadsTitlesRolesAndManagers: a project with no fields of
// its own for them offers a task by a person's title, their roles, or as
// the starter's manager, and an ended position no longer counts.
func TestWhoDoesThisReadsTitlesRolesAndManagers(t *testing.T) {
	w := newWorld(t)
	w.defineDepartmentAndGrade(t)
	dana := w.seedPerson(t, "dana", "dana@example.com")
	agus := w.seedPerson(t, "agus", "agus@example.com")
	hana := w.seedPerson(t, "hana", "hana@example.com")
	finance := w.newOrgGroup(t, "Finance")
	w.place(t, finance, dana, map[string]any{"title": "Clerk", "reports_to_id": agus, "main": true})
	w.place(t, finance, agus, map[string]any{"title": "Finance manager", "main": true})
	w.place(t, finance, hana, map[string]any{"title": "Clerk"})
	w.newRole(t, "Approver")
	if code, raw := w.setRoles(t, hana, "Approver"); code != http.StatusOK {
		t.Fatalf("give hana a role: %d %s", code, raw)
	}

	rules := map[string]entities.MatchCondition{
		"by-title":   {Field: entities.MatchTitle, Op: entities.MatchIs, Value: "finance manager"},
		"by-role":    {Field: entities.MatchRoles, Op: entities.MatchIs, Value: "Approver"},
		"by-manager": {Field: entities.MatchUsername, Op: entities.MatchSameAsStarter, StarterField: entities.MatchReportsTo},
	}
	want := map[string]string{"by-title": "agus", "by-role": "hana", "by-manager": "agus"}
	for key, c := range rules {
		if err := w.deployMatch(t, key, entities.PeopleMatch{Where: []entities.MatchCondition{c}}); err != nil {
			t.Fatalf("deploy %s: %v", key, err)
		}
		if got := candidates(w.approval(t, key, nil)); got != want[key] {
			t.Errorf("%s went to %q, want %s", key, got, want[key])
		}
	}

	if code, chain, raw := w.chain(t, dana, "managers", ""); code != http.StatusOK || usernames(chain) != "agus" {
		t.Errorf("dana's managers by her position: %d %s, want agus", code, raw)
	}
	if code, chain, raw := w.chain(t, agus, "reports", ""); code != http.StatusOK || usernames(chain) != "dana" {
		t.Errorf("agus's reports by their positions: %d %s, want dana", code, raw)
	}

	ended := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	w.place(t, finance, agus, map[string]any{"title": "Finance manager", "main": true, "valid_until": ended})
	task := w.approval(t, "by-title", nil)
	if got := candidates(task); got != "" {
		t.Errorf("after agus's position ended the task went to %q, want nobody", got)
	}
}

