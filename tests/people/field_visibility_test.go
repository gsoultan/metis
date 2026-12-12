package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// tokenFor signs in a new account of the world's organization holding roles.
func (w world) tokenFor(t *testing.T, username string, roles ...string) string {
	t.Helper()
	system := entities.WithSystemContext(t.Context())
	if err := w.svc.CreateUser(system, entities.User{
		ID: uuid.Must(uuid.NewV7()), Username: username, Roles: roles,
		Organizations: []*entities.Organization{{ID: w.org}},
	}, userPassword); err != nil {
		t.Fatalf("seed %s: %v", username, err)
	}
	_, token, err := w.svc.Login(t.Context(), username, userPassword)
	if err != nil {
		t.Fatalf("sign %s in: %v", username, err)
	}
	return token
}

func (w world) fieldsAs(t *testing.T, token, username string) map[string]string {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/participants?project_id="+w.project.String(), token, nil)
	if code != http.StatusOK {
		t.Fatalf("list people: %d %s", code, raw)
	}
	var out struct {
		Participants []entities.WorkflowUser `json:"participants"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range out.Participants {
		if p.Username == username {
			return p.Fields
		}
	}
	t.Fatalf("no %s in People", username)
	return nil
}

// An administrator decides who may read a field's values. Everyone else
// reads People without them, cannot set them, and cannot loosen who may;
// a rule still routes by them, and says "hidden" where it would say one.
func TestWhoMayReadAFieldsValues(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	designer := w.tokenFor(t, "dewi", entities.RoleDesigner)
	if code, body := w.defineField(t, "salary_band", map[string]any{
		"label": "Salary band", "kind": "choice", "options": []string{"A", "B", "C"},
		"visibility": map[string]any{"who": "admins"},
	}); code != http.StatusOK {
		t.Fatalf("define salary_band: %d %s", code, body)
	}
	for username, band := range map[string]string{"dana": "A", "agus": "C", "tono": "C"} {
		if code, body := w.setFields(t, w.userToken, ids[username], map[string]string{"salary_band": band}); code != http.StatusOK {
			t.Fatalf("set %s's band: %d %s", username, code, body)
		}
	}

	if got := w.fieldsAs(t, w.userToken, "agus")["salary_band"]; got != "C" {
		t.Errorf("the administrator reads agus's band as %q; want C", got)
	}
	asDesigner := w.fieldsAs(t, designer, "agus")
	if _, shown := asDesigner["salary_band"]; shown || asDesigner["grade"] != "Manager" {
		t.Errorf("the designer reads agus as %v; want his grade and no band", asDesigner)
	}
	if code, _ := w.setFields(t, designer, ids["agus"], map[string]string{"salary_band": "A"}); code != http.StatusForbidden {
		t.Errorf("the designer set a band they may not read: %d", code)
	}
	code, _ := w.do(t, http.MethodPut, "/api/v1/person-fields/salary_band?project_id="+w.project.String(), designer, map[string]any{
		"label": "Salary band", "kind": "choice", "options": []string{"A", "B", "C"}, "visibility": map[string]any{"who": "everyone"},
	})
	if code != http.StatusForbidden {
		t.Errorf("the designer made the band readable by everyone: %d", code)
	}
	code, body := w.do(t, http.MethodPut, "/api/v1/person-fields/salary_band?project_id="+w.project.String(), designer, map[string]any{
		"label": "Pay band", "kind": "choice", "options": []string{"A", "B", "C"},
	})
	if code != http.StatusOK {
		t.Errorf("the designer could not rename the field: %d %s", code, body)
	}
	if got := w.fieldsAs(t, designer, "agus")["salary_band"]; got != "" {
		t.Errorf("a rename made the band readable: %q", got)
	}

	// A rule still routes by the band, and the run does not record it.
	sameBand := entities.PeopleMatch{Where: []entities.MatchCondition{
		{Field: "salary_band", Op: entities.MatchIs, Value: "C"},
		{Field: "department", Op: entities.MatchSameAsStarter},
	}}
	if err := w.deployMatch(t, "band", sameBand); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	task := w.approval(t, "band", nil)
	if got := candidates(task); got != "agus" {
		t.Errorf("the band's rule went to %q; want agus", got)
	}
	run, err := w.svc.GetInstance(entities.WithTenantContext(t.Context(), w.tenant(t)), task.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	starter, _ := run.Variables[entities.StarterVariable].(map[string]any)
	if _, recorded := starter["salary_band"]; recorded || starter["department"] != "Finance" {
		t.Errorf("the run recorded the starter as %v; want their department and no band", starter)
	}
	byStarter := entities.PeopleMatch{Where: []entities.MatchCondition{{Field: "salary_band", Op: entities.MatchSameAsStarter}}, IncludeStarter: true}
	code, raw := w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+w.project.String(), designer,
		map[string]any{"match": byStarter, "starter": "dana"})
	if code != http.StatusOK {
		t.Fatalf("try: %d %s", code, raw)
	}
	var out struct {
		Outcome entities.MatchOutcome `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Outcome.Rule != "Pay band is the starter's salary_band (hidden)" || len(out.Outcome.Usernames) != 1 {
		t.Errorf("a rule by the starter's band reads %+v; want dana, with the band hidden", out.Outcome)
	}
}
