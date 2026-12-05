package platformteam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// The platform team makes an organization with its first administrator from
// Global, and does not join it: the administrator works in it, the team
// member who made it does not.
func TestTheTeamCreatesAnOrganizationWithItsFirstAdministrator(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	ownerID, ownerToken := h.account(t, "founder", true)
	aliceToken := h.memberOf(t, "alice", h.org)

	create := map[string]any{
		"name": "Globex", "description": "the second tenant",
		"administrator": map[string]string{"username": "gina", "password": password},
	}
	if status, body := h.call(t, aliceToken, http.MethodPost, "/api/v1/platform/organizations", create); status != http.StatusForbidden {
		t.Fatalf("an account off the team created an organization: status %d (%s)", status, body)
	}
	status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/organizations", create)
	if status != http.StatusOK {
		t.Fatalf("create Globex: status %d (%s)", status, body)
	}
	var made struct {
		Organization    entities.Organization `json:"organization"`
		AdministratorID uuid.UUID             `json:"administrator_id"`
	}
	if err := json.Unmarshal([]byte(body), &made); err != nil || made.Organization.ID == uuid.Nil || made.AdministratorID == uuid.Nil {
		t.Fatalf("no organization or administrator came back: %s", body)
	}
	globex := made.Organization.ID

	ginaToken := h.signIn(t, "gina")
	if status, body := h.callIn(t, ginaToken, globex, http.MethodGet, "/api/v1/organizations/platform-access"); status != http.StatusOK {
		t.Errorf("Globex's first administrator cannot administer it: status %d (%s)", status, body)
	}
	if status, _ := h.callIn(t, ownerToken, globex, http.MethodGet, "/api/v1/projects"); status != http.StatusForbidden {
		t.Errorf("the owner joined the organization it created: status %d, want 403", status)
	}

	for name, bad := range map[string]map[string]any{
		"no name":       {"name": " ", "administrator": map[string]string{"username": "x1", "password": password}},
		"no username":   {"name": "Initech", "administrator": map[string]string{"password": password}},
		"both kinds":    {"name": "Initech", "administrator": map[string]string{"account_id": made.AdministratorID.String(), "username": "x3"}},
		"no password":   {"name": "Initech", "administrator": map[string]string{"username": "x4"}},
		"a team member": {"name": "Initech", "administrator": map[string]string{"account_id": ownerID.String()}},
	} {
		if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/organizations", bad); status != http.StatusBadRequest {
			t.Errorf("%s: status %d (%s), want 400", name, status, body)
		}
	}
	if _, found := h.organizations(t, ownerToken)[globex]; !found {
		t.Error("Globex is not in the platform's list")
	}
	for _, o := range h.organizations(t, ownerToken) {
		if o.Name == "Initech" {
			t.Error("a refused organization was left behind")
		}
	}
}

// Any organization gets an administrator from Global: an account that exists
// joins it, a member gains the role beside its own, and a new account is made
// in it. Its administrators are told.
func TestTheTeamAddsAnAdministratorToAnyOrganization(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	beta, err := h.svc.CreateOrganization(entities.WithSystemContext(context.Background()), "Beta", "")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken := h.adminOf(t, "bea", beta.ID)
	bobToken := h.memberOf(t, "bob", h.org)
	carlToken := h.memberOf(t, "carl", beta.ID)
	ids := map[string]uuid.UUID{}
	for _, name := range []string{"bob", "carl"} {
		u, err := h.svc.GetUserByUsername(entities.WithSystemContext(context.Background()), name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = u.ID
	}

	path := "/api/v1/platform/organizations/" + beta.ID.String() + "/administrators"
	if status, body := h.call(t, bobToken, http.MethodPost, path, map[string]string{"account_id": ids["bob"].String()}); status != http.StatusForbidden {
		t.Fatalf("an account off the team made itself an administrator: status %d (%s)", status, body)
	}
	if status, _ := h.callIn(t, carlToken, beta.ID, http.MethodGet, "/api/v1/organizations/platform-access"); status != http.StatusForbidden {
		t.Fatalf("carl administers Beta before he was made an administrator: status %d", status)
	}
	for _, who := range []map[string]string{
		{"account_id": ids["bob"].String()},
		{"account_id": ids["carl"].String()},
		{"username": "dina", "password": password},
	} {
		if status, body := h.call(t, ownerToken, http.MethodPost, path, who); status != http.StatusOK {
			t.Fatalf("add %v: status %d (%s)", who, status, body)
		}
	}
	for name, token := range map[string]string{"bob": h.signIn(t, "bob"), "carl": h.signIn(t, "carl"), "dina": h.signIn(t, "dina")} {
		if status, body := h.callIn(t, token, beta.ID, http.MethodGet, "/api/v1/organizations/platform-access"); status != http.StatusOK {
			t.Errorf("%s does not administer Beta: status %d (%s)", name, status, body)
		}
	}
	if status, _ := h.callIn(t, ownerToken, beta.ID, http.MethodGet, "/api/v1/projects"); status != http.StatusForbidden {
		t.Errorf("the owner joined Beta by adding its administrators: status %d, want 403", status)
	}
	if status, body := h.callIn(t, betaAdminToken, beta.ID, http.MethodGet, "/api/v1/notifications"); status != http.StatusOK ||
		!strings.Contains(body, "founder") || !strings.Contains(body, "dina") {
		t.Errorf("Beta's administrator was not told: status %d (%s)", status, body)
	}
	if status, _ := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/organizations/"+uuid.NewString()+"/administrators",
		map[string]string{"account_id": ids["bob"].String()}); status != http.StatusNotFound {
		t.Errorf("an administrator for no organization: status %d, want 404", status)
	}
}

// An organization is deleted only once suspended, only with its name typed,
// and only once it has no project left: its runs and history are not wiped
// by one request.
func TestAnOrganizationIsDeletedOnlyWhenSuspendedAndNamed(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	sys := entities.WithSystemContext(context.Background())
	beta, err := h.svc.CreateOrganization(sys, "Beta", "")
	if err != nil {
		t.Fatal(err)
	}
	betaAdminToken := h.adminOf(t, "bea", beta.ID)
	project, err := h.svc.CreateProject(entities.WithTenantContext(sys, entities.TenantContext{TenantID: beta.ID.String()}), beta.ID, "Payroll", "")
	if err != nil {
		t.Fatal(err)
	}

	path := "/api/v1/platform/organizations/" + beta.ID.String()
	named := map[string]string{"confirm_name": "Beta"}
	if status, body := h.call(t, betaAdminToken, http.MethodDelete, path, named); status != http.StatusForbidden {
		t.Fatalf("Beta's administrator deleted it from Global: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodDelete, path, named); status != http.StatusBadRequest ||
		!strings.Contains(body, "suspend") {
		t.Fatalf("a running organization was deleted: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, path+"/suspend", map[string]string{"reason": "closing"}); status != http.StatusOK {
		t.Fatalf("suspend Beta: status %d (%s)", status, body)
	}
	for _, typed := range []string{"", "beta", "Beta "} {
		if status, body := h.call(t, ownerToken, http.MethodDelete, path, map[string]string{"confirm_name": typed}); status != http.StatusBadRequest {
			t.Errorf("deleted with %q typed: status %d (%s)", typed, status, body)
		}
	}
	if status, body := h.call(t, ownerToken, http.MethodDelete, path, named); status != http.StatusBadRequest ||
		!strings.Contains(body, "project") {
		t.Fatalf("an organization with a project was deleted: status %d (%s)", status, body)
	}

	if err := h.svc.DeleteProject(entities.WithTenantContext(sys, entities.TenantContext{TenantID: beta.ID.String()}), project.ID); err != nil {
		t.Fatal(err)
	}
	if status, body := h.call(t, ownerToken, http.MethodDelete, path, named); status != http.StatusOK {
		t.Fatalf("delete Beta: status %d (%s)", status, body)
	}
	if _, found := h.organizations(t, ownerToken)[beta.ID]; found {
		t.Error("Beta is still listed")
	}
	if status, _ := h.call(t, ownerToken, http.MethodDelete, path, named); status != http.StatusNotFound {
		t.Errorf("deleting it again: status %d, want 404", status)
	}
	if _, ok := h.organizations(t, ownerToken)[h.org]; !ok {
		t.Error("deleting Beta took Acme with it")
	}
}
