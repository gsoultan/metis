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

func (w world) orgGroupsPath(suffix string) string {
	return "/api/v1/organizations/" + w.org.String() + "/people-groups" + suffix
}

func (w world) newOrgGroup(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"INSERT INTO workflow_groups (project_id, organization_id, name) VALUES ($1, $2, $3) RETURNING id", w.project, w.org, name).Scan(&id); err != nil {
		t.Fatalf("seed group %s: %v", name, err)
	}
	return id
}

func (w world) orgGroups(t *testing.T) map[string]entities.OrganizationGroup {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, w.orgGroupsPath(""), w.userToken, nil)
	var out struct {
		Groups []entities.OrganizationGroup `json:"groups"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list the groups: %d %s", code, raw)
	}
	byName := map[string]entities.OrganizationGroup{}
	for _, g := range out.Groups {
		byName[g.Name] = g
	}
	return byName
}

func (w world) mainGroups(t *testing.T, person uuid.UUID) int {
	t.Helper()
	var n int
	if err := w.conn.Main().QueryRow(t.Context(),
		"SELECT count(*) FROM workflow_group_memberships WHERE workflow_user_id = $1 AND main", person).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAnOrganizationsGroupsNestAndHaveHeads: groups are moved inside one
// another and given a kind, a move that would make a loop is refused, a
// person is made a group's head and given one main group, and none of it
// reaches another organization.
func TestAnOrganizationsGroupsNestAndHaveHeads(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	finance := w.newOrgGroup(t, "Finance")
	payables := w.newOrgGroup(t, "Payables")

	t.Run("a group is moved and given a kind", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+payables.String()), w.userToken,
			map[string]any{"parent_id": finance, "kind": " Team "})
		if code != http.StatusOK {
			t.Fatalf("move payables: %d %s", code, raw)
		}
		got := w.orgGroups(t)["Payables"]
		if got.ParentID == nil || *got.ParentID != finance || got.Kind != "Team" {
			t.Fatalf("payables = %+v, want inside finance as a Team", got)
		}
	})

	t.Run("a loop is refused", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+finance.String()), w.userToken, map[string]any{"parent_id": payables})
		if code != http.StatusBadRequest {
			t.Fatalf("finance into payables: %d %s, want 400", code, raw)
		}
		if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+finance.String()), w.userToken, map[string]any{"parent_id": finance}); code != http.StatusBadRequest {
			t.Fatalf("finance into itself: %d %s, want 400", code, raw)
		}
	})

	t.Run("a change that asks for nothing is refused", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+finance.String()), w.userToken, map[string]any{}); code != http.StatusBadRequest {
			t.Fatalf("empty change: %d %s, want 400", code, raw)
		}
	})

	t.Run("a head is named and a person has one main group", func(t *testing.T) {
		for _, g := range []uuid.UUID{finance, payables} {
			if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+g.String()+"/members/"+ada.String()), w.userToken,
				map[string]any{"role": "head", "main": true}); code != http.StatusOK {
				t.Fatalf("make ada head of %s: %d %s", g, code, raw)
			}
		}
		if n := w.mainGroups(t, ada); n != 1 {
			t.Fatalf("ada has %d main groups, want 1", n)
		}
		groups := w.orgGroups(t)
		if heads := groups["Finance"].Heads; len(heads) != 1 || heads[0].Username != "ada" || groups["Finance"].Members != 1 {
			t.Fatalf("finance = %+v, want ada as its one head", groups["Finance"])
		}
		code, raw := w.do(t, http.MethodGet, w.orgGroupsPath("/"+payables.String()+"/members"), w.userToken, nil)
		var out struct {
			Members []entities.GroupMember `json:"members"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || len(out.Members) != 1 || !out.Members[0].Main {
			t.Fatalf("payables' members: %d %s, want ada with payables as her main group", code, raw)
		}
	})

	t.Run("an unknown role is refused", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+finance.String()+"/members/"+ada.String()), w.userToken,
			map[string]any{"role": "owner"}); code != http.StatusBadRequest {
			t.Fatalf("role owner: %d %s, want 400", code, raw)
		}
	})

	t.Run("a person is taken out", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodDelete, w.orgGroupsPath("/"+finance.String()+"/members/"+ada.String()), w.userToken, nil); code != http.StatusOK {
			t.Fatalf("take ada out: %d %s", code, raw)
		}
		if g := w.orgGroups(t)["Finance"]; g.Members != 0 || len(g.Heads) != 0 {
			t.Fatalf("finance = %+v, want nobody", g)
		}
	})

	t.Run("another organization's groups and people are not reached", func(t *testing.T) {
		elsewhere := uuid.Must(uuid.NewV7())
		if err := w.repo.Organization().Create(entities.WithSystemContext(t.Context()), models.OrganizationModel{
			Base: models.Base{ID: models.UUID(elsewhere)}, Name: "Elsewhere",
		}); err != nil {
			t.Fatal(err)
		}
		foreign := w.newProject(t, elsewhere, "Foreign")
		eve := w.personIn(t, foreign, "eve")
		var theirs uuid.UUID
		if err := w.conn.Main().QueryRow(t.Context(),
			"INSERT INTO workflow_groups (project_id, organization_id, name) VALUES ($1, $2, 'theirs') RETURNING id", foreign, elsewhere).Scan(&theirs); err != nil {
			t.Fatal(err)
		}
		if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+finance.String()+"/members/"+eve.String()), w.userToken, map[string]any{}); code != http.StatusNotFound {
			t.Fatalf("put eve in finance: %d %s, want 404", code, raw)
		}
		if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+theirs.String()), w.userToken, map[string]any{"kind": "Team"}); code != http.StatusNotFound {
			t.Fatalf("change their group: %d %s, want 404", code, raw)
		}
		if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+payables.String()), w.userToken, map[string]any{"parent_id": theirs}); code != http.StatusBadRequest {
			t.Fatalf("move payables into their group: %d %s, want 400", code, raw)
		}
		code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+elsewhere.String()+"/people-groups", w.userToken, nil)
		if code == http.StatusOK {
			t.Fatalf("listed another organization's groups: %d %s", code, raw)
		}
	})
}

// TestAnOrganizationsPeopleAreListedWithTheirGroups: the organization's
// People page lists everybody in the organization, whichever project made
// them, with the groups each is in and their main one, and finds them by
// name.
func TestAnOrganizationsPeopleAreListedWithTheirGroups(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	hiring := w.newProject(t, w.org, "Hiring")
	w.personIn(t, hiring, "cy")
	finance := w.newOrgGroup(t, "Finance")
	if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+finance.String()+"/members/"+ada.String()), w.userToken,
		map[string]any{"main": true}); code != http.StatusOK {
		t.Fatalf("put ada in finance: %d %s", code, raw)
	}

	list := func(query string) (int, []entities.OrganizationPerson, string) {
		code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+w.org.String()+"/people"+query, w.userToken, nil)
		var out struct {
			People []entities.OrganizationPerson `json:"people"`
			Total  int64                         `json:"total"`
		}
		if code == http.StatusOK && json.Unmarshal([]byte(raw), &out) != nil {
			t.Fatalf("read %s", raw)
		}
		return code, out.People, raw
	}

	code, people, raw := list("")
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, raw)
	}
	names := map[string]entities.OrganizationPerson{}
	for _, p := range people {
		names[p.Username] = p
	}
	if _, ok := names["cy"]; !ok {
		t.Fatalf("cy, made in another project, is missing: %s", raw)
	}
	if got := names["ada"]; len(got.Groups) != 1 || got.Groups[0] != finance || got.MainGroup == nil || *got.MainGroup != finance {
		t.Fatalf("ada = %+v, want finance as her one and main group", got)
	}
	if _, people, raw := list("?q=CY&page=1&page_size=10"); len(people) != 1 || people[0].Username != "cy" {
		t.Fatalf("search for cy: %s", raw)
	}
	elsewhere := uuid.Must(uuid.NewV7())
	if code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+elsewhere.String()+"/people", w.userToken, nil); code == http.StatusOK {
		t.Fatalf("listed another organization's people: %d %s", code, raw)
	}
}

// TestDuplicatePeopleAcrossProjectsAreFound: a person made once in each of
// two projects is listed as one likely person, with what the records
// disagree on, and listing them changes nothing.
func TestDuplicatePeopleAcrossProjectsAreFound(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	hiring := w.newProject(t, w.org, "Hiring")
	again := w.personIn(t, hiring, "Ada")
	w.personIn(t, hiring, "nobody-else")

	code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+w.org.String()+"/people/duplicates", w.userToken, nil)
	var out struct {
		Duplicates []entities.DuplicatePeople `json:"duplicates"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("find duplicates: %d %s", code, raw)
	}
	if len(out.Duplicates) != 1 {
		t.Fatalf("duplicates = %s, want one set", raw)
	}
	set := out.Duplicates[0]
	ids := []uuid.UUID{set.People[0].ID, set.People[1].ID}
	if set.Reason != "username" || len(set.People) != 2 || !slices.Contains(ids, ada) || !slices.Contains(ids, again) ||
		!slices.Contains(set.Conflicts, "username") {
		t.Fatalf("set = %+v, want ada and Ada by username, disagreeing on the username", set)
	}
	if got := w.usernamesIn(t, hiring); !slices.Contains(got, "Ada") {
		t.Fatalf("finding duplicates changed the project: %v", got)
	}
}
