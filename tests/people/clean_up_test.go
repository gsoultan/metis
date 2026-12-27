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

func (w world) uses(t *testing.T) map[string]entities.PersonUsage {
	t.Helper()
	code, body := w.do(t, http.MethodGet, "/api/v1/participants/uses?project_id="+w.project.String(), w.userToken, nil)
	if code != http.StatusOK {
		t.Fatalf("read what needs each person: %d %s", code, body)
	}
	var reply struct {
		People []entities.PersonUsage `json:"people"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatalf("read %s: %v", body, err)
	}
	out := map[string]entities.PersonUsage{}
	for _, p := range reply.People {
		out[p.Username] = p
	}
	return out
}

func hasUse(p entities.PersonUsage, kind, name string) bool {
	return slices.ContainsFunc(p.Uses, func(u entities.PersonUse) bool { return u.Kind == kind && u.Name == name })
}

// TestCleaningUpPeopleRemovesOnlyThoseNothingNeeds: a person is kept while an
// open task, a live model, a live decision table or another person still
// names them, and the clean-up reads that again rather than trusting the list
// it was shown.
func TestCleaningUpPeopleRemovesOnlyThoseNothingNeeds(t *testing.T) {
	w := newWorld(t)
	system := entities.WithSystemContext(t.Context())
	tenant := entities.WithTenantContext(system, w.tenant(t))

	ids := map[string]uuid.UUID{}
	for _, name := range []string{"bob", "cy", "dee", "eli", "fay", "gus"} {
		ids[name] = w.personIn(t, w.project, name)
	}
	ids["ada"] = w.personIn(t, w.project, "ada")
	// ivy reports to hal through her position in Finance.
	ids["hal"] = w.seedPerson(t, "hal", "hal@example.com")
	ids["ivy"] = w.seedPerson(t, "ivy", "ivy@example.com")
	w.place(t, w.newOrgGroup(t, "Finance"), ids["ivy"], map[string]any{"reports_to_id": ids["hal"], "main": true})

	// cy holds an open task.
	w.startTask(t, w.project, "for-cy", entities.Node{Assignee: "cy"})
	// A live model's people rule names dee outright.
	if _, err := w.svc.SavePersonField(tenant, w.project, entities.PersonField{Key: "reports_to", Label: "Reports to", Kind: entities.PersonFieldPerson}, "dana"); err != nil {
		t.Fatalf("make the reports-to field: %v", err)
	}
	if err := w.deployMatch(t, "names-dee", entities.PeopleMatch{Where: []entities.MatchCondition{{Field: "reports_to", Op: entities.MatchIs, Value: "dee"}}}); err != nil {
		t.Fatalf("deploy the model naming dee: %v", err)
	}
	// fay reports to eli: eli is needed by fay, and fay by nobody.
	w.exec(t, `UPDATE workflow_users SET fields = '{"reports_to":"eli"}' WHERE id = $1`, ids["fay"])
	// A live decision table chooses gus.
	if _, err := w.svc.CreateDecision(tenant, entities.DecisionDefinition{
		ID: uuid.Must(uuid.NewV7()), Project: &entities.Project{ID: w.project}, Key: "approver", Name: "Approver",
		Inputs:  []entities.DecisionInput{{ID: "in1", Label: "Amount", Expression: "amount", Type: "number"}},
		Outputs: []entities.DecisionOutput{{ID: "out1", Label: "Approver", Name: "approver", Type: "string"}},
		Rules:   []entities.DecisionRule{{ID: "r1", Inputs: []string{"> 100"}, Outputs: []any{`"gus"`}}},
	}); err != nil {
		t.Fatalf("deploy the decision naming gus: %v", err)
	}

	got := w.uses(t)
	if p := got["bob"]; len(p.Uses) != 0 {
		t.Errorf("bob: %+v, want nothing needing him", p.Uses)
	}
	if p := got["cy"]; !slices.ContainsFunc(p.Uses, func(u entities.PersonUse) bool { return u.Kind == entities.PersonUseOpenTask && u.Count == 1 }) {
		t.Errorf("cy: %+v, want her open task", p.Uses)
	}
	if p := got["cy"]; !hasUse(p, entities.PersonUseModel, "for-cy") {
		t.Errorf("cy: %+v, want the model that assigns her", p.Uses)
	}
	if p := got["dee"]; !hasUse(p, entities.PersonUseModel, "names-dee") {
		t.Errorf("dee: %+v, want the model whose rule names her", p.Uses)
	}
	if p := got["eli"]; !hasUse(p, entities.PersonUsePerson, "fay") {
		t.Errorf("eli: %+v, want fay, who reports to him", p.Uses)
	}
	if p := got["gus"]; !hasUse(p, entities.PersonUseDecision, "approver") {
		t.Errorf("gus: %+v, want the decision that chooses him", p.Uses)
	}
	if p := got["hal"]; !hasUse(p, entities.PersonUsePerson, "ivy") {
		t.Errorf("hal: %+v, want ivy, who reports to him in her position", p.Uses)
	}
	if p := got["ivy"]; len(p.Uses) != 0 {
		t.Errorf("ivy: %+v; holding a position under somebody does not make anyone need her", p.Uses)
	}
	if p := got["fay"]; len(p.Uses) != 0 {
		t.Errorf("fay: %+v; reporting to somebody does not make anyone need her", p.Uses)
	}

	// Ask for everybody, as a stale list would: only bob, fay and ada go.
	everyone := []string{}
	for _, id := range ids {
		everyone = append(everyone, id.String())
	}
	everyone = append(everyone, uuid.Must(uuid.NewV7()).String())
	code, body := w.do(t, http.MethodPost, "/api/v1/participants/clean-up", w.userToken, map[string]any{"project_id": w.project.String(), "ids": everyone})
	if code != http.StatusOK {
		t.Fatalf("clean up: %d %s", code, body)
	}
	var reply struct {
		Result entities.PeopleCleanUp `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatal(err)
	}
	removed := slices.Sorted(slices.Values(reply.Result.Removed))
	if !slices.Equal(removed, []string{"ada", "bob", "fay", "ivy"}) {
		t.Fatalf("removed %v, want ada, bob, fay and ivy", removed)
	}
	if len(reply.Result.Kept) != 6 {
		t.Fatalf("kept %+v, want cy, dee, eli, gus, hal and the stranger", reply.Result.Kept)
	}
	if left := w.usernamesIn(t, w.project); !slices.Equal(left, []string{"cy", "dee", "eli", "gus", "hal"}) {
		t.Fatalf("people left = %v, want cy, dee, eli, gus and hal", left)
	}

	// Another organization's administrator cleans up nothing here.
	elsewhere := uuid.Must(uuid.NewV7())
	if err := w.repo.Organization().Create(system, models.OrganizationModel{Base: models.Base{ID: models.UUID(elsewhere)}, Name: "Elsewhere"}); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.CreateUser(system, entities.User{
		ID: uuid.Must(uuid.NewV7()), Username: "ghost", Roles: []string{entities.RoleAdmin}, Organizations: []*entities.Organization{{ID: elsewhere}},
	}, userPassword); err != nil {
		t.Fatal(err)
	}
	_, ghost, err := w.svc.Login(t.Context(), "ghost", userPassword)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := w.do(t, http.MethodPost, "/api/v1/participants/clean-up", ghost, map[string]any{"project_id": w.project.String(), "ids": []string{ids["cy"].String()}}); code == http.StatusOK {
		t.Errorf("another organization's administrator cleaned up: %s", body)
	}
	if code, body := w.do(t, http.MethodGet, "/api/v1/participants/uses?project_id="+w.project.String(), ghost, nil); code == http.StatusOK {
		t.Errorf("another organization's administrator read who is needed: %s", body)
	}
	if code, _ := w.do(t, http.MethodPost, "/api/v1/participants/clean-up", w.userToken, map[string]any{"project_id": w.project.String(), "ids": []string{}}); code != http.StatusBadRequest {
		t.Errorf("an empty clean-up answered %d, want 400", code)
	}
}
