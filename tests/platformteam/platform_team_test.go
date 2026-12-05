// Package platformteam_test proves the platform team: who runs the
// installation above every organization, who decides that, and how the
// ownership changes hands.
//
// Through the real HTTP chain, because the gate is the chain.
package platformteam_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/app"
	"github.com/gsoultan/metis/internal/pkg/health"
	"github.com/gsoultan/metis/server/domains/entities"
	observersimpl "github.com/gsoultan/metis/server/domains/observers/impl"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints"
	"github.com/gsoultan/metis/server/repositories"
	"github.com/gsoultan/metis/tests/testutils"
)

const password = "platform-team-test-password"

type harness struct {
	server *httptest.Server
	svc    services.ServiceFacade
	org    uuid.UUID
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	conn := testutils.SetupTestDB(t)
	repo := repositories.NewRepository(conn)
	sse := observersimpl.NewSSEObserver()
	svc := services.NewServiceFacade(repo, observersimpl.NewEventDispatcher(), sse, "platform-team-test-secret", nil, nil, nil)
	handler, _ := app.BuildAPIHandler(svc, endpoints.MakeEndpoints(svc), sse, nil, map[string]health.Checker{}, conn)
	h := &harness{server: httptest.NewServer(handler), svc: svc}
	t.Cleanup(h.server.Close)
	org, err := svc.CreateOrganization(context.Background(), "Acme", "")
	if err != nil {
		t.Fatalf("create the organization: %v", err)
	}
	h.org = org.ID
	return h
}

// account creates an account in the organization, holding the administrator
// role in every organization when admin is set, and signs it in.
func (h *harness) account(t *testing.T, username string, admin bool) (uuid.UUID, string) {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	var roles []string
	if admin {
		roles = []string{entities.RoleAdmin}
	}
	tctx := entities.WithTenantContext(context.Background(), entities.TenantContext{TenantID: h.org.String()})
	if err := h.svc.CreateUser(tctx, entities.User{
		ID:            id,
		Username:      username,
		Roles:         roles,
		Organizations: []*entities.Organization{{ID: h.org}},
	}, password); err != nil {
		t.Fatalf("create %s: %v", username, err)
	}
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
	return id, out.Token
}

func (h *harness) call(t *testing.T, token, method, path string, body any) (int, string) {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, h.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}

func (h *harness) standing(t *testing.T, token string) entities.PlatformStanding {
	t.Helper()
	status, body := h.call(t, token, http.MethodGet, "/api/v1/platform/me", nil)
	if status != http.StatusOK {
		t.Fatalf("ask what the account is on the platform: status %d (%s)", status, body)
	}
	var standing entities.PlatformStanding
	if err := json.Unmarshal([]byte(body), &standing); err != nil {
		t.Fatalf("read the standing: %v (%s)", err, body)
	}
	return standing
}

func (h *harness) team(t *testing.T, token string) []entities.PlatformTeamMember {
	t.Helper()
	status, body := h.call(t, token, http.MethodGet, "/api/v1/platform/team", nil)
	if status != http.StatusOK {
		t.Fatalf("list the team: status %d (%s)", status, body)
	}
	var out struct {
		Members []entities.PlatformTeamMember `json:"members"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("read the team: %v (%s)", err, body)
	}
	return out.Members
}

// With nobody named by the operator, the account that set the installation up
// — the oldest holding the administrator role in every organization — is its
// owner. Another administrator, of the same organization and holding the same
// role, is not on the team, and reaches neither the team nor what every
// organization shares.
func TestTheAccountThatSetTheInstallationUpIsItsOwner(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	setUp, ownerToken := h.account(t, "set-up", true)
	_, otherToken := h.account(t, "other-admin", true)

	if got := h.standing(t, ownerToken); got.Role != entities.PlatformOwner {
		t.Fatalf("the account that set the installation up is %+v on the platform, want its owner", got)
	}
	if got := h.standing(t, otherToken); got.OnTeam() {
		t.Fatalf("another administrator is %+v on the platform, want nothing", got)
	}
	members := h.team(t, ownerToken)
	if len(members) != 1 || members[0].AccountID != setUp || members[0].Role != entities.PlatformOwner {
		t.Fatalf("the team is %+v, want the owner alone", members)
	}
	if status, body := h.call(t, otherToken, http.MethodGet, "/api/v1/platform/team", nil); status != http.StatusForbidden {
		t.Fatalf("an administrator off the team listed it: status %d (%s)", status, body)
	}
	if status, body := h.call(t, otherToken, http.MethodGet, "/api/v1/machines", nil); status != http.StatusForbidden {
		t.Fatalf("an administrator off the team reached the servers: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodGet, "/api/v1/machines", nil); status != http.StatusOK {
		t.Fatalf("the owner could not reach the servers: status %d (%s)", status, body)
	}
}

// The first account the operator names is the owner, whoever set the
// installation up; while it does not exist yet, nobody else is made owner.
func TestTheOperatorsChoiceIsTheOwner(t *testing.T) {
	chosen := uuid.Must(uuid.NewV7())
	t.Setenv("METIS_PLATFORM_ADMINS", chosen.String())
	h := newHarness(t)
	_, setUpToken := h.account(t, "set-up", true)

	if got := h.standing(t, setUpToken); got.OnTeam() {
		t.Fatalf("with the operator's choice not created yet, the account that set up is %+v, want nothing", got)
	}

	tctx := entities.WithTenantContext(context.Background(), entities.TenantContext{TenantID: h.org.String()})
	if err := h.svc.CreateUser(tctx, entities.User{ID: chosen, Username: "chosen",
		Organizations: []*entities.Organization{{ID: h.org}}}, password); err != nil {
		t.Fatalf("create the operator's choice: %v", err)
	}
	members, err := h.svc.ListPlatformTeam(signedInAs(chosen, "chosen"))
	if err != nil {
		t.Fatalf("the operator's choice could not list the team: %v", err)
	}
	if len(members) != 1 || members[0].AccountID != chosen || members[0].Role != entities.PlatformOwner {
		t.Fatalf("the team is %+v, want the operator's choice as owner", members)
	}
}

// Only the owner decides who else runs the platform. A super administrator
// runs it, and cannot add or remove anybody.
func TestOnlyTheOwnerAddsAndRemovesSuperAdministrators(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "owner", true)
	superAdmin, superToken := h.account(t, "super", true)
	third, thirdToken := h.account(t, "third", true)

	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team",
		map[string]string{"account_id": superAdmin.String()}); status != http.StatusOK {
		t.Fatalf("the owner could not add a super administrator: status %d (%s)", status, body)
	}
	if got := h.standing(t, superToken); got.Role != entities.PlatformSuperAdmin {
		t.Fatalf("the account added is %+v, want a super administrator", got)
	}
	if status, body := h.call(t, superToken, http.MethodGet, "/api/v1/machines", nil); status != http.StatusOK {
		t.Fatalf("a super administrator could not reach the servers: status %d (%s)", status, body)
	}
	if status, body := h.call(t, superToken, http.MethodPost, "/api/v1/platform/team",
		map[string]string{"account_id": third.String()}); status != http.StatusForbidden {
		t.Fatalf("a super administrator added somebody: status %d (%s)", status, body)
	}
	if status, body := h.call(t, thirdToken, http.MethodPost, "/api/v1/platform/team",
		map[string]string{"account_id": third.String()}); status != http.StatusForbidden {
		t.Fatalf("an administrator off the team added themselves: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team",
		map[string]string{"account_id": superAdmin.String()}); status != http.StatusBadRequest {
		t.Fatalf("adding a super administrator twice: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodDelete, "/api/v1/platform/team/"+superAdmin.String(), nil); status != http.StatusOK {
		t.Fatalf("the owner could not remove the super administrator: status %d (%s)", status, body)
	}
	if got := h.standing(t, superToken); got.OnTeam() {
		t.Fatalf("the account removed is %+v, want nothing", got)
	}
	if status, body := h.call(t, superToken, http.MethodGet, "/api/v1/machines", nil); status != http.StatusForbidden {
		t.Fatalf("a removed super administrator still reached the servers: status %d (%s)", status, body)
	}
}

// The ownership changes hands only when the super administrator it was
// offered to accepts it; the owner becomes a super administrator, and there is
// still one owner.
func TestTheOwnershipIsHandedOverOnlyWhenAccepted(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	owner, ownerToken := h.account(t, "owner", true)
	successor, successorToken := h.account(t, "successor", false)
	_, bystanderToken := h.account(t, "bystander", true)

	if status, body := h.call(t, successorToken, http.MethodPost, "/api/v1/platform/ownership/accept", nil); status != http.StatusNotFound {
		t.Fatalf("an account nobody offered the ownership took it: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/ownership/offer",
		map[string]string{"account_id": successor.String()}); status != http.StatusNotFound {
		t.Fatalf("the ownership was offered to an account off the team: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team",
		map[string]string{"account_id": successor.String()}); status != http.StatusOK {
		t.Fatalf("add the successor: status %d (%s)", status, body)
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/ownership/offer",
		map[string]string{"account_id": successor.String()}); status != http.StatusOK {
		t.Fatalf("offer the ownership: status %d (%s)", status, body)
	}
	if got := h.standing(t, successorToken); got.Role != entities.PlatformSuperAdmin || !got.OwnershipOffered {
		t.Fatalf("before accepting, the successor is %+v, want a super administrator with an offer", got)
	}
	if status, body := h.call(t, bystanderToken, http.MethodPost, "/api/v1/platform/ownership/accept", nil); status != http.StatusNotFound {
		t.Fatalf("somebody else took the ownership offered: status %d (%s)", status, body)
	}
	if status, body := h.call(t, successorToken, http.MethodPost, "/api/v1/platform/ownership/accept", nil); status != http.StatusOK {
		t.Fatalf("accept the ownership: status %d (%s)", status, body)
	}

	members := h.team(t, successorToken)
	roles := map[uuid.UUID]string{}
	for _, m := range members {
		roles[m.AccountID] = m.Role
	}
	if roles[successor] != entities.PlatformOwner || roles[owner] != entities.PlatformSuperAdmin || len(members) != 2 {
		t.Fatalf("after the handover the team is %+v, want the successor owner and the old owner a super administrator", members)
	}
	if members[0].AccountID != successor {
		t.Fatalf("the team is listed %+v, want the owner first", members)
	}
	if status, body := h.call(t, ownerToken, http.MethodDelete, "/api/v1/platform/team/"+successor.String(), nil); status != http.StatusForbidden {
		t.Fatalf("the old owner still decides who runs the platform: status %d (%s)", status, body)
	}
}

// Asking what an account is on the platform needs no organization role, and
// a request with nobody signed in is refused.
func TestAskingWhatYouAreOnThePlatformNeedsOnlyASignIn(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	h.account(t, "owner", true)
	_, memberToken := h.account(t, "member", false)
	if got := h.standing(t, memberToken); got.OnTeam() {
		t.Fatalf("a member is %+v on the platform, want nothing", got)
	}
	if status, body := h.call(t, "", http.MethodGet, "/api/v1/platform/me", nil); status != http.StatusUnauthorized {
		t.Fatalf("asked with nobody signed in: status %d (%s)", status, body)
	}
}

// The owner's account is not deleted while it owns the platform: it would keep
// its place on the team with nobody able to sign in to use it.
func TestThePlatformOwnersAccountIsKeptUntilTheOwnershipIsHandedOn(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	owner, ownerToken := h.account(t, "owner", true)
	superAdmin, superToken := h.account(t, "super", true)
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/team",
		map[string]string{"account_id": superAdmin.String()}); status != http.StatusOK {
		t.Fatalf("add the super administrator: status %d (%s)", status, body)
	}

	status, body := h.call(t, superToken, http.MethodDelete, "/api/v1/users/"+owner.String(), nil)
	if status != http.StatusBadRequest || !strings.Contains(body, "owns the platform") {
		t.Fatalf("deleting the owner's account: status %d (%s), want 400 saying it owns the platform", status, body)
	}
	if got := h.standing(t, ownerToken); got.Role != entities.PlatformOwner {
		t.Fatalf("after the refusal the owner is %+v, want still the owner", got)
	}
}
