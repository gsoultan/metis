package platformteam_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// A super administrator whose home is Global belongs to no organization and
// holds no role. The owner creates the account straight onto the team; it
// signs in, reaches every platform page, and works in an organization only
// once assigned to it.
func TestASuperAdministratorInGlobalNeedsNoOrganization(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	aliceToken := h.memberOf(t, "alice", h.org)

	create := map[string]string{"username": "rina", "display_name": "Rina", "password": password}
	if status, body := h.call(t, aliceToken, http.MethodPost, "/api/v1/platform/team/accounts", create); status != http.StatusForbidden {
		t.Fatalf("an account off the team created a super administrator: status %d (%s)", status, body)
	}
	status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team/accounts", create)
	if status != http.StatusOK {
		t.Fatalf("create rina: status %d (%s)", status, body)
	}
	var made struct {
		AccountID uuid.UUID `json:"account_id"`
	}
	if err := json.Unmarshal([]byte(body), &made); err != nil || made.AccountID == uuid.Nil {
		t.Fatalf("no account id came back: %s", body)
	}
	if status, _ := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team/accounts", create); status == http.StatusOK {
		t.Error("a second account with the same username was created")
	}
	if status, _ := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team/accounts",
		map[string]string{"username": "nopass", "password": ""}); status != http.StatusBadRequest {
		t.Errorf("an account with no password: status %d, want 400", status)
	}

	rinaToken := h.signIn(t, "rina")
	if got := h.standing(t, rinaToken); got.Role != "SUPER_ADMIN" {
		t.Fatalf("rina is %+v on the platform, want a super administrator", got)
	}
	for _, path := range []string{
		"/api/v1/machines", "/api/v1/machines/joins", "/api/v1/settings/server",
		"/api/v1/server-connections", "/api/v1/connector-manifests", "/api/v1/platform/organizations",
	} {
		if status, body := h.call(t, rinaToken, http.MethodGet, path, nil); status != http.StatusOK {
			t.Errorf("rina, in Global, could not reach %s: status %d (%s)", path, status, body)
		}
	}
	if status, _ := h.call(t, rinaToken, http.MethodGet, "/api/v1/projects", nil); status != http.StatusForbidden {
		t.Errorf("rina reached an organization's data with no organization: status %d", status)
	}
	if status, _ := h.callIn(t, rinaToken, h.org, http.MethodGet, "/api/v1/machines"); status != http.StatusForbidden {
		t.Errorf("rina named an organization she is not in on a platform page: status %d, want 403", status)
	}

	assign := "/api/v1/platform/organizations/" + h.org.String() + "/assignment"
	if status, body := h.call(t, rinaToken, http.MethodPost, assign, map[string]any{"role": "VIEWER", "reason": "x"}); status != http.StatusBadRequest {
		t.Errorf("an unknown role: status %d (%s), want 400", status, body)
	}
	if status, body := h.call(t, rinaToken, http.MethodPost, assign, map[string]any{"role": "OPERATOR", "reason": "ticket 7"}); status != http.StatusOK {
		t.Fatalf("rina assigns herself: status %d (%s)", status, body)
	}
	if status, body := h.callIn(t, rinaToken, h.org, http.MethodGet, "/api/v1/projects"); status != http.StatusOK {
		t.Errorf("rina, assigned, could not work in the organization: status %d (%s)", status, body)
	}

	if status, _ := h.call(t, aliceToken, http.MethodGet, "/api/v1/machines", nil); status != http.StatusForbidden {
		t.Errorf("an organization's member reached a platform page: status %d", status)
	}
}
