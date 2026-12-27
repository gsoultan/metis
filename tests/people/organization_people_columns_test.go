package people_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// orgPeople lists the organization's people, by username.
func (w world) orgPeople(t *testing.T) map[string]entities.OrganizationPerson {
	t.Helper()
	return w.orgPeopleAs(t, w.userToken)
}

// orgPeopleAs lists the organization's people as the holder of token.
func (w world) orgPeopleAs(t *testing.T, token string) map[string]entities.OrganizationPerson {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/organizations/"+w.org.String()+"/people", token, nil)
	var out struct {
		People []entities.OrganizationPerson `json:"people"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list the organization's people: %d %s", code, raw)
	}
	byName := map[string]entities.OrganizationPerson{}
	for _, p := range out.People {
		byName[p.Username] = p
	}
	return byName
}

func projectNames(refs []entities.ProjectRef) []string {
	names := make([]string, 0, len(refs))
	for _, r := range refs {
		names = append(names, r.Name)
	}
	return names
}

// TestAnOrganizationsPeopleShowWhoTheyReportToAndWhereTheyWork: the People
// list says who each person reports to in their main position, and which of
// the organization's projects can give them work, as each project's scope
// says: picked by name, in a chosen group or a group inside it, or everyone.
func TestAnOrganizationsPeopleShowWhoTheyReportToAndWhereTheyWork(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	home := w.scalar(t, "SELECT name FROM projects WHERE id = $1", w.project)
	hiring := w.newProject(t, w.org, "Hiring")
	cy := w.personIn(t, hiring, "cy")
	ops := w.newProject(t, w.org, "Ops")

	finance := w.newOrgGroup(t, "Finance")
	payables := w.newOrgGroup(t, "Payables")
	if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+payables.String()), w.userToken, map[string]any{"parent_id": finance}); code != http.StatusOK {
		t.Fatalf("put payables inside finance: %d %s", code, raw)
	}
	w.place(t, payables, ada, map[string]any{"main": true, "reports_to_id": cy})

	if code, _, raw := w.setPeopleScope(t, hiring, false, map[string]any{"mode": "groups", "groups": []uuid.UUID{finance}, "people": []uuid.UUID{cy}}); code != http.StatusOK {
		t.Fatalf("hiring by groups: %d %s", code, raw)
	}
	if code, _, raw := w.setPeopleScope(t, ops, false, map[string]any{"mode": "everyone"}); code != http.StatusOK {
		t.Fatalf("ops for everyone: %d %s", code, raw)
	}

	people := w.orgPeople(t)
	wantAda := []string{"Hiring", "Ops", home}
	slices.Sort(wantAda)
	if got := projectNames(people["ada"].Projects); !slices.Equal(got, wantAda) {
		t.Fatalf("ada works in %v, want %v: picked at home, inside finance for hiring, everyone in ops", got, wantAda)
	}
	if got := projectNames(people["cy"].Projects); !slices.Equal(got, []string{"Hiring", "Ops"}) {
		t.Fatalf("cy works in %v, want Hiring and Ops", got)
	}
	if got := people["ada"].ReportsTo; got == nil || got.ID != cy || got.Username != "cy" {
		t.Fatalf("ada reports to %+v, want cy from her main position", got)
	}
	if got := people["cy"].ReportsTo; got != nil {
		t.Fatalf("cy reports to %+v, want nobody", got)
	}

	t.Run("a project that leaves a group out stops listing its people", func(t *testing.T) {
		if code, _, raw := w.setPeopleScope(t, hiring, false, map[string]any{"mode": "groups", "groups": []uuid.UUID{}, "people": []uuid.UUID{cy}}); code != http.StatusOK {
			t.Fatalf("hiring without finance: %d %s", code, raw)
		}
		if got := projectNames(w.orgPeople(t)["ada"].Projects); slices.Contains(got, "Hiring") {
			t.Fatalf("ada still works in hiring: %v", got)
		}
	})
}

// TestAnOrganizationsPeopleShowTheFieldValuesTheCallerMayRead: the People
// list carries each person's field values, such as their grade, and leaves
// out the values of a field the caller may not read.
func TestAnOrganizationsPeopleShowTheFieldValuesTheCallerMayRead(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	if code, body := w.defineField(t, "grade", map[string]any{"label": "Grade", "kind": "choice", "options": []string{"Staff", "Manager"}}); code != http.StatusOK {
		t.Fatalf("define grade: %d %s", code, body)
	}
	if code, body := w.defineField(t, "salary_band", map[string]any{"label": "Salary band", "kind": "text", "visibility": map[string]any{"who": "admins"}}); code != http.StatusOK {
		t.Fatalf("define salary band: %d %s", code, body)
	}
	if code, body := w.setFields(t, w.userToken, ada, map[string]string{"grade": "Manager", "salary_band": "C"}); code != http.StatusOK {
		t.Fatalf("set ada's fields: %d %s", code, body)
	}

	if got := w.orgPeople(t)["ada"].Fields; got["grade"] != "Manager" || got["salary_band"] != "C" {
		t.Fatalf("an administrator reads ada's fields as %v, want her grade and salary band", got)
	}
	designer := w.tokenFor(t, "dewi", entities.RoleDesigner)
	got := w.orgPeopleAs(t, designer)["ada"].Fields
	if got["grade"] != "Manager" {
		t.Fatalf("a designer reads ada's fields as %v, want her grade", got)
	}
	if _, ok := got["salary_band"]; ok {
		t.Fatalf("a designer read ada's salary band, which only administrators may: %v", got)
	}
}
