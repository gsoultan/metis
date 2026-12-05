package platformteam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

// The platform team's landing page reads every database the installation
// keeps data in, the background work, and each organization's use: its
// members, administrators and projects, whether it is suspended. Nobody off
// the team reads it.
func TestTheOverviewShowsTheDatabaseAndEachOrganizationsUse(t *testing.T) {
	t.Setenv("METIS_PLATFORM_ADMINS", "")
	h := newHarness(t)
	_, ownerToken := h.account(t, "founder", true)
	aliceToken := h.memberOf(t, "alice", h.org)
	sys := entities.WithSystemContext(context.Background())
	beta, err := h.svc.CreateOrganization(sys, "Beta", "")
	if err != nil {
		t.Fatal(err)
	}
	h.adminOf(t, "bea", beta.ID)
	inBeta := entities.WithTenantContext(sys, entities.TenantContext{TenantID: beta.ID.String()})
	for _, name := range []string{"Payroll", "Hiring"} {
		if _, err := h.svc.CreateProject(inBeta, beta.ID, name, ""); err != nil {
			t.Fatal(err)
		}
	}
	if status, body := h.call(t, ownerToken, http.MethodPost, "/api/v1/platform/organizations/"+beta.ID.String()+"/suspend",
		map[string]string{"reason": "audit"}); status != http.StatusOK {
		t.Fatalf("suspend Beta: status %d (%s)", status, body)
	}

	if status, _ := h.call(t, aliceToken, http.MethodGet, "/api/v1/platform/overview", nil); status != http.StatusForbidden {
		t.Fatalf("an account off the team read the overview: status %d", status)
	}
	status, body := h.call(t, ownerToken, http.MethodGet, "/api/v1/platform/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("read the overview: status %d (%s)", status, body)
	}
	var got entities.PlatformOverview
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("read the overview: %v (%s)", err, body)
	}
	if got.At.IsZero() || got.Servers == nil {
		t.Errorf("the overview has no time or no server list: %s", body)
	}
	if len(got.Databases) == 0 || got.Databases[0].Name != "main" || got.Databases[0].Error != "" ||
		got.Databases[0].SizeBytes <= 0 || got.Databases[0].Connections < 1 || got.Databases[0].MaxConnections < 1 {
		t.Errorf("the main database reads %+v", got.Databases)
	}
	if got.Jobs.Waiting < 0 || got.Jobs.Running < 0 || (got.Jobs.Waiting == 0) != (got.Jobs.OldestWaitingSince == nil) {
		t.Errorf("the jobs read %+v", got.Jobs)
	}
	byName := map[string]entities.PlatformOrganizationUsage{}
	for _, o := range got.Organizations {
		byName[o.Name] = o
	}
	if b := byName["Beta"]; b.ID != beta.ID || !b.Suspended || b.Members != 1 || b.Administrators != 1 ||
		b.Projects != 2 || b.RunningProcesses != 0 || b.WaitingTasks != 0 {
		t.Errorf("Beta reads %+v, want suspended, one member who administers it, two projects", b)
	}
	if a := byName["Acme"]; a.ID != h.org || a.Suspended || a.Members != 2 || a.Administrators != 0 {
		t.Errorf("Acme reads %+v, want two members and no administrator of its own", a)
	}
}
