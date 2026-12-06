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

// memberOf creates an account that works in the organizations named, and
// signs it in.
func (h *harness) memberOf(t *testing.T, username string, orgs ...uuid.UUID) string {
	t.Helper()
	var in []*entities.Organization
	for _, id := range orgs {
		in = append(in, &entities.Organization{ID: id})
	}
	// As the system, as setting up an installation does: an account in two
	// organizations is no one organization's to create.
	if err := h.svc.CreateUser(entities.WithSystemContext(context.Background()), entities.User{ID: uuid.Must(uuid.NewV7()), Username: username, Organizations: in}, password); err != nil {
		t.Fatalf("create %s: %v", username, err)
	}
	return h.signIn(t, username)
}

func (h *harness) signIn(t *testing.T, username string) string {
	t.Helper()
	status, body := h.call(t, "", http.MethodPost, "/api/v1/login", map[string]string{"username": username, "password": password})
	if status != http.StatusOK {
		t.Fatalf("sign %s in: status %d (%s)", username, status, body)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Token == "" {
		t.Fatalf("signing %s in returned no token: %s", username, body)
	}
	return out.Token
}

// projectsIn lists the projects of the organization named, or of the one the
// account works in when none is.
func (h *harness) projectsIn(t *testing.T, token string, org uuid.UUID) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+"/api/v1/projects", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if org != uuid.Nil {
		req.Header.Set("X-Organization-ID", org.String())
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (h *harness) organizations(t *testing.T, token string) map[uuid.UUID]entities.PlatformOrganization {
	t.Helper()
	status, body := h.call(t, token, http.MethodGet, "/api/v1/platform/organizations", nil)
	if status != http.StatusOK {
		t.Fatalf("list the organizations: status %d (%s)", status, body)
	}
	var out struct {
		Organizations []entities.PlatformOrganization `json:"organizations"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("read the organizations: %v (%s)", err, body)
	}
	byID := map[uuid.UUID]entities.PlatformOrganization{}
	for _, o := range out.Organizations {
		byID[o.ID] = o
	}
	return byID
}

// Suspending an organization closes it: nobody in it signs in or works in it,
// an account in another organization too keeps working there, and the
// platform team that suspended it still signs in. Reactivating it opens it
// again.
func TestASuspendedOrganizationIsClosedUntilItIsReactivated(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	other, err := h.svc.CreateOrganization(context.Background(), "Beta", "")
	if err != nil {
		t.Fatalf("create the other organization: %v", err)
	}
	aliceToken := h.memberOf(t, "alice", h.org)
	bobToken := h.memberOf(t, "bob", h.org, other.ID)
	suspend := "/api/v1/platform/organizations/" + h.org.String() + "/suspend"
	reactivate := "/api/v1/platform/organizations/" + h.org.String() + "/reactivate"

	if status, body := h.call(t, aliceToken, http.MethodPost, suspend, map[string]string{"reason": "mine"}); status != http.StatusForbidden {
		t.Fatalf("an account off the platform team suspended an organization: status %d (%s)", status, body)
	}
	if status, body := h.call(t, aliceToken, http.MethodGet, "/api/v1/platform/organizations", nil); status != http.StatusForbidden {
		t.Fatalf("an account off the platform team listed every organization: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, suspend, map[string]string{"reason": "  "}); status != http.StatusBadRequest {
		t.Fatalf("a suspension without a reason: status %d (%s), want 400", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, suspend, map[string]string{"reason": strings.Repeat("x", 1025)}); status != http.StatusBadRequest {
		t.Fatalf("a reason over 1024 characters: status %d (%s), want 400", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/organizations/not-an-id/suspend", map[string]string{"reason": "x"}); status != http.StatusBadRequest {
		t.Fatalf("suspending a malformed id: status %d (%s), want 400", status, body)
	}

	if status, body := h.call(t, ownerToken, http.MethodPost, suspend, map[string]string{"reason": "unpaid invoices"}); status != http.StatusOK {
		t.Fatalf("suspend: status %d (%s)", status, body)
	}
	listed := h.organizations(t, ownerToken)[h.org]
	if !listed.Suspended() || listed.SuspensionReason != "unpaid invoices" || listed.SuspendedBy != "founder" {
		t.Fatalf("the suspended organization is listed as %+v", listed)
	}
	if h.organizations(t, ownerToken)[other.ID].Suspended() {
		t.Fatal("the other organization is listed as suspended")
	}

	if status := h.projectsIn(t, aliceToken, uuid.Nil); status != http.StatusForbidden {
		t.Errorf("a token from before the suspension still works there: status %d", status)
	}
	if status, body := h.call(t, "", http.MethodPost, "/api/v1/login", map[string]string{"username": "alice", "password": password}); status != http.StatusForbidden {
		t.Errorf("an account only in the suspended organization signed in: status %d (%s)", status, body)
	}
	if status := h.projectsIn(t, bobToken, uuid.Nil); status != http.StatusOK {
		t.Errorf("an account in another organization too could not work there: status %d", status)
	}
	if status := h.projectsIn(t, bobToken, h.org); status != http.StatusForbidden {
		t.Errorf("an account reached the suspended organization by naming it: status %d", status)
	}
	h.signIn(t, "bob")
	h.signIn(t, "founder")

	if status, body := h.call(t, ownerToken, http.MethodPost, suspend, map[string]string{"reason": "again"}); status == http.StatusOK {
		t.Errorf("suspending a suspended organization succeeded: %s", body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, reactivate, nil); status != http.StatusOK {
		t.Fatalf("reactivate: status %d (%s)", status, body)
	}
	if h.organizations(t, ownerToken)[h.org].Suspended() {
		t.Fatal("the reactivated organization is still listed as suspended")
	}
	if status := h.projectsIn(t, h.signIn(t, "alice"), uuid.Nil); status != http.StatusOK {
		t.Errorf("the organization did not open again on reactivation: status %d", status)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, reactivate, nil); status == http.StatusOK {
		t.Errorf("reactivating an organization that is not suspended succeeded: %s", body)
	}
}
