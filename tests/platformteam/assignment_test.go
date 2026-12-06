package platformteam_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// adminOf creates an account that administers one organization alone, and
// signs it in.
func (h *harness) adminOf(t *testing.T, username string, org uuid.UUID) string {
	t.Helper()
	tctx := entities.WithTenantContext(context.Background(), entities.TenantContext{TenantID: org.String()})
	if err := h.svc.CreateUser(tctx, entities.User{
		ID: uuid.Must(uuid.NewV7()), Username: username,
		Organizations:     []*entities.Organization{{ID: org}},
		OrganizationRoles: []string{entities.RoleAdmin},
	}, password); err != nil {
		t.Fatalf("create %s: %v", username, err)
	}
	return h.signIn(t, username)
}

func (h *harness) callIn(t *testing.T, token string, org uuid.UUID, method, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, h.server.URL+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Organization-ID", org.String())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}

func assignmentsIn(t *testing.T, body string) []entities.PlatformAssignment {
	t.Helper()
	var out struct {
		Assignments []entities.PlatformAssignment `json:"assignments"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("read the assignments: %v (%s)", err, body)
	}
	return out.Assignments
}

// The platform team belongs to no organization it did not join. A member
// sees one organization's data only while assigned to it, with the role they
// chose, for the days they chose; its administrators are told and read who
// was let in; ending it, or leaving the team, closes the organization again.
func TestThePlatformTeamWorksInAnOrganizationOnlyWhileAssignedToIt(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	beta, err := h.svc.CreateOrganization(context.Background(), "Beta", "")
	if err != nil {
		t.Fatalf("create the organization: %v", err)
	}
	betaAdminToken := h.adminOf(t, "beta-admin", beta.ID)
	aliceToken := h.memberOf(t, "alice", h.org)
	assign := "/api/v1/platform/organizations/" + beta.ID.String() + "/assignment"

	if status, _ := h.callIn(t, ownerToken, beta.ID, http.MethodGet, "/api/v1/projects"); status != http.StatusForbidden {
		t.Fatalf("the owner reached an organization it is not in, unassigned: status %d", status)
	}
	if status, body := h.call(t, aliceToken, http.MethodPost, assign, map[string]any{"role": "ADMIN", "reason": "x"}); status != http.StatusForbidden {
		t.Fatalf("an account off the team assigned itself: status %d (%s)", status, body)
	}
	for name, body := range map[string]map[string]any{
		"no reason":      {"role": "ADMIN", "reason": " "},
		"no such role":   {"role": "OWNER", "reason": "audit"},
		"too long":       {"role": "ADMIN", "reason": "audit", "days": 91},
		"a negative day": {"role": "ADMIN", "reason": "audit", "days": -1},
	} {
		if status, out := h.call(t, ownerToken, http.MethodPost, assign, body); status != http.StatusBadRequest {
			t.Errorf("%s: status %d (%s), want 400", name, status, out)
		}
	}

	status, body := h.call(t, ownerToken, http.MethodPost, assign, map[string]any{"role": "operator", "reason": "ticket 42"})
	if status != http.StatusOK {
		t.Fatalf("assign: status %d (%s)", status, body)
	}
	var made entities.PlatformAssignment
	if err := json.Unmarshal([]byte(body), &made); err != nil {
		t.Fatalf("read the assignment: %v (%s)", err, body)
	}
	if made.Role != entities.RoleOperator || made.OrganizationID != beta.ID {
		t.Errorf("the assignment is %+v, want the operator role in Beta", made)
	}
	if days := made.ExpiresAt.Sub(made.AssignedAt); days != 7*24*time.Hour {
		t.Errorf("the assignment lasts %v, want the usual seven days", days)
	}

	if status, body := h.callIn(t, ownerToken, beta.ID, http.MethodGet, "/api/v1/projects"); status != http.StatusOK {
		t.Fatalf("the assigned owner could not work in the organization: status %d (%s)", status, body)
	}
	status, body = h.call(t, ownerToken, http.MethodGet, "/api/v1/platform/assignments", nil)
	if mine := assignmentsIn(t, body); status != http.StatusOK || len(mine) != 1 || mine[0].OrganizationName != "Beta" {
		t.Errorf("the owner's assignments are %+v (status %d), want Beta", mine, status)
	}

	status, body = h.callIn(t, betaAdminToken, beta.ID, http.MethodGet, "/api/v1/organizations/platform-access")
	if seen := assignmentsIn(t, body); status != http.StatusOK || len(seen) != 1 || seen[0].Username != "founder" || seen[0].Reason != "ticket 42" {
		t.Errorf("Beta's administrator reads %+v (status %d), want the founder's assignment", seen, status)
	}
	if status, body := h.callIn(t, betaAdminToken, beta.ID, http.MethodGet, "/api/v1/notifications"); status != http.StatusOK ||
		!strings.Contains(body, "founder") || !strings.Contains(body, "ticket 42") {
		t.Errorf("Beta's administrator was not told: status %d (%s)", status, body)
	}
	if status, _ := h.callIn(t, aliceToken, h.org, http.MethodGet, "/api/v1/organizations/platform-access"); status != http.StatusForbidden {
		t.Errorf("an account that administers nothing read who was let in: status %d", status)
	}

	if status, body := h.call(t, ownerToken, http.MethodDelete, assign, nil); status != http.StatusOK {
		t.Fatalf("end the assignment: status %d (%s)", status, body)
	}
	if status, _ := h.callIn(t, ownerToken, beta.ID, http.MethodGet, "/api/v1/projects"); status != http.StatusForbidden {
		t.Errorf("the owner still works in the organization after ending the assignment: status %d", status)
	}
	if status, _ := h.call(t, ownerToken, http.MethodDelete, assign, nil); status != http.StatusNotFound {
		t.Errorf("ending an assignment that is not open: status %d, want 404", status)
	}
	status, body = h.callIn(t, betaAdminToken, beta.ID, http.MethodGet, "/api/v1/organizations/platform-access")
	if seen := assignmentsIn(t, body); status != http.StatusOK || len(seen) != 1 || seen[0].EndedAt == nil {
		t.Errorf("the ended assignment is not kept as ended: %+v", seen)
	}
}

// Leaving the team ends what being on it let the account into, and a
// suspended organization takes nobody in.
func TestLeavingTheTeamEndsItsAssignments(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	beta, err := h.svc.CreateOrganization(context.Background(), "Beta", "")
	if err != nil {
		t.Fatalf("create the organization: %v", err)
	}
	h.memberOf(t, "budi", h.org)
	budi, err := h.svc.GetUserByUsername(entities.WithSystemContext(context.Background()), "budi")
	if err != nil {
		t.Fatalf("read budi: %v", err)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team", map[string]string{"account_id": budi.ID.String()}); status != http.StatusOK {
		t.Fatalf("add budi to the team: status %d (%s)", status, body)
	}
	budiToken := h.signIn(t, "budi")
	assign := "/api/v1/platform/organizations/" + beta.ID.String() + "/assignment"
	if status, body := h.call(t, budiToken, http.MethodPost, assign, map[string]any{"role": "ADMIN", "reason": "migration", "days": 90}); status != http.StatusOK {
		t.Fatalf("budi assigns himself: status %d (%s)", status, body)
	}
	if status, _ := h.callIn(t, budiToken, beta.ID, http.MethodGet, "/api/v1/projects"); status != http.StatusOK {
		t.Fatalf("budi could not work in Beta: status %d", status)
	}
	if status, body := h.call(t, ownerToken, http.MethodDelete, "/api/v1/platform/team/"+budi.ID.String(), nil); status != http.StatusOK {
		t.Fatalf("remove budi: status %d (%s)", status, body)
	}
	if status, _ := h.callIn(t, budiToken, beta.ID, http.MethodGet, "/api/v1/projects"); status != http.StatusForbidden {
		t.Errorf("budi still works in Beta after leaving the team: status %d", status)
	}

	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/organizations/"+beta.ID.String()+"/suspend",
		map[string]string{"reason": "unpaid"}); status != http.StatusOK {
		t.Fatalf("suspend: status %d (%s)", status, body)
	}
	if status, _ := h.call(t, ownerToken, http.MethodPost, assign, map[string]any{"role": "ADMIN", "reason": "look"}); status != http.StatusBadRequest {
		t.Errorf("assigning to a suspended organization: status %d, want 400", status)
	}
}
