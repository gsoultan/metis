package people_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// TestAnOrganizationKeepsItsOwnValuesForASharedPerson: Globex records its own
// facts about ada, whom Acme shares with it, under its own fields. Globex
// routes by them and Acme never sees them; Acme's values for her never reach
// Globex; deleting Globex's field clears only Globex's value; and the values
// end with the share.
func TestAnOrganizationKeepsItsOwnValuesForASharedPerson(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	globex, globexProject, globexAdmin := w.otherOrganization(t, "Globex", "gina")

	if code, raw := w.do(t, http.MethodPut, organizationFieldsPath(w.org, "grade"), w.userToken,
		map[string]any{"label": "Grade", "kind": "text"}); code != http.StatusOK {
		t.Fatalf("acme defines grade: %d %s", code, raw)
	}
	if code, raw := w.setFields(t, w.userToken, ada, map[string]string{"grade": "Manager"}); code != http.StatusOK {
		t.Fatalf("acme sets ada's grade: %d %s", code, raw)
	}
	for _, key := range []string{"grade", "site"} {
		if code, raw := w.do(t, http.MethodPut, organizationFieldsPath(globex, key), globexAdmin,
			map[string]any{"label": key, "kind": "text"}); code != http.StatusOK {
			t.Fatalf("globex defines %s: %d %s", key, code, raw)
		}
	}
	globexFields := func(fields map[string]string) (int, string) {
		return w.do(t, http.MethodPut, "/api/v1/participants/"+ada.String()+"/fields?project_id="+globexProject.String(), globexAdmin,
			map[string]any{"fields": fields})
	}

	share := w.shareWith(t, ada, globex, globexAdmin)

	t.Run("not before Globex's project can reach her", func(t *testing.T) {
		if code, raw := globexFields(map[string]string{"grade": "Lead"}); code != http.StatusNotFound {
			t.Fatalf("globex set ada's fields outside its project: %d %s, want 404", code, raw)
		}
	})
	if code, _, raw := w.setScopeAs(t, globexAdmin, globexProject, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}}); code != http.StatusOK {
		t.Fatalf("globex picks ada: %d %s", code, raw)
	}

	t.Run("Globex sets values of its own", func(t *testing.T) {
		code, raw := globexFields(map[string]string{"grade": "Lead", "site": "Jakarta"})
		var set struct {
			Fields map[string]string `json:"fields"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &set) != nil {
			t.Fatalf("globex sets ada's fields: %d %s", code, raw)
		}
		want := map[string]string{"grade": "Lead", "site": "Jakarta"}
		if !maps.Equal(set.Fields, want) {
			t.Fatalf("globex set %v, want %v", set.Fields, want)
		}
		if got := w.fieldsIn(t, globexProject, "ada"); !maps.Equal(got, want) {
			t.Fatalf("ada in globex's project has %v, want %v", got, want)
		}
		if got := w.peopleOf(t, globex, globexAdmin)["ada"].Fields; !maps.Equal(got, want) {
			t.Fatalf("ada on globex's People has %v, want %v", got, want)
		}
	})

	t.Run("Acme keeps its own and sees none of Globex's", func(t *testing.T) {
		if got := w.fieldsOf(t, "ada"); !maps.Equal(got, map[string]string{"grade": "Manager"}) {
			t.Fatalf("ada at acme has %v, want only acme's grade", got)
		}
		if got := w.peopleOf(t, w.org, w.userToken)["ada"].Fields; !maps.Equal(got, map[string]string{"grade": "Manager"}) {
			t.Fatalf("ada on acme's People has %v, want only acme's grade", got)
		}
		home := w.scalar(t, `SELECT fields::text FROM workflow_users WHERE id = $1`, ada)
		if strings.Contains(home, "Jakarta") || strings.Contains(home, "Lead") {
			t.Fatalf("ada's home record holds globex's values: %s", home)
		}
	})

	t.Run("Globex routes by its values", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+globexProject.String(), globexAdmin,
			map[string]any{"match": rule(entities.MatchCondition{Field: "site", Op: entities.MatchIs, Value: "Jakarta"})})
		var out struct {
			Outcome entities.MatchOutcome `json:"outcome"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || strings.Join(out.Outcome.Usernames, ",") != "ada" {
			t.Fatalf("site is Jakarta in globex: %d %s, want ada", code, raw)
		}
		code, raw = w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+globexProject.String(), globexAdmin,
			map[string]any{"match": rule(entities.MatchCondition{Field: "grade", Op: entities.MatchIs, Value: "Manager"})})
		out.Outcome = entities.MatchOutcome{}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || len(out.Outcome.Usernames) != 0 {
			t.Fatalf("acme's grade matched in globex: %d %s, want nobody", code, raw)
		}
	})

	t.Run("deleting Globex's field clears only Globex's value", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodDelete, organizationFieldsPath(globex, "grade"), globexAdmin, nil); code != http.StatusOK {
			t.Fatalf("globex deletes grade: %d %s", code, raw)
		}
		if got := w.fieldsIn(t, globexProject, "ada"); !maps.Equal(got, map[string]string{"site": "Jakarta"}) {
			t.Fatalf("ada in globex's project has %v, want only site", got)
		}
		if got := w.fieldsOf(t, "ada"); !maps.Equal(got, map[string]string{"grade": "Manager"}) {
			t.Fatalf("ada at acme has %v, want acme's grade untouched", got)
		}
	})

	t.Run("the values end with the share", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodDelete, sharesPath(globex, "/"+share.String()), globexAdmin, nil); code != http.StatusOK {
			t.Fatalf("end: %d %s", code, raw)
		}
		w.shareWith(t, ada, globex, globexAdmin)
		if code, _, raw := w.setScopeAs(t, globexAdmin, globexProject, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}}); code != http.StatusOK {
			t.Fatalf("globex picks ada again: %d %s", code, raw)
		}
		if got := w.fieldsIn(t, globexProject, "ada"); len(got) != 0 {
			t.Fatalf("ada shared again arrives with %v, want nothing", got)
		}
	})
}

// shareWith shares person with org and has org accept, returning the share.
func (w world) shareWith(t *testing.T, person, org uuid.UUID, orgAdmin string) uuid.UUID {
	t.Helper()
	code, raw := w.do(t, http.MethodPost, "/api/v1/organizations/"+w.org.String()+"/people/"+person.String()+"/shares", w.userToken,
		map[string]any{"organization_id": org})
	var shared struct {
		Share entities.PersonShare `json:"share"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &shared) != nil {
		t.Fatalf("share: %d %s", code, raw)
	}
	if code, raw := w.do(t, http.MethodPost, sharesPath(org, "/"+shared.Share.ID.String()+"/accept"), orgAdmin, nil); code != http.StatusOK {
		t.Fatalf("accept: %d %s", code, raw)
	}
	return shared.Share.ID
}

// fieldsIn is a person's values as a project reads them.
func (w world) fieldsIn(t *testing.T, project uuid.UUID, username string) map[string]string {
	t.Helper()
	people, err := w.svc.ListWorkflowUsers(entities.WithSystemContext(t.Context()), project, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range people {
		if p.Username == username {
			return p.Fields
		}
	}
	t.Fatalf("no person %s in %s", username, project)
	return nil
}
