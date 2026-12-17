package userimport_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// projectBeside adds another project to the fixture's organization.
func projectBeside(t *testing.T, of uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := connOf(t).Main().QueryRow(system(t),
		"INSERT INTO projects (organization_id, name) SELECT organization_id, 'Sales' FROM projects WHERE id = $1 RETURNING id", of).Scan(&id); err != nil {
		t.Fatalf("seed a second project: %v", err)
	}
	return id
}

func byUsername(t *testing.T, project uuid.UUID, username string) (entities.WorkflowUser, error) {
	t.Helper()
	return pg.NewWorkflowUserRepository(connOf(t)).GetByUsername(system(t), project, username)
}

func liveRecords(t *testing.T, username string) int {
	t.Helper()
	var n int
	if err := connOf(t).Main().QueryRow(system(t),
		"SELECT count(*) FROM workflow_users WHERE username = $1 AND deleted_at IS NULL", username).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAnImportFindsThePersonTheOrganizationHas: somebody one project brought
// in is the same person when another project imports them. The second
// project gets them on its list, not a second record; their home project
// keeps deciding their name, email and whether they are active, and the
// import says where it disagreed.
func TestAnImportFindsThePersonTheOrganizationHas(t *testing.T) {
	ctx, svc, payments := fixture(t)
	sales := projectBeside(t, payments)
	if _, err := svc.ImportWorkflowUsers(ctx, payments, strings.NewReader("username,display_name,email,active\nada,Ada Lovelace,ada@acme.test,yes\n")); err != nil {
		t.Fatalf("payments imports ada: %v", err)
	}

	summary, err := svc.ImportWorkflowUsers(ctx, sales, strings.NewReader("username,display_name,email,active\nada,Ada L.,ada@acme.test,no\nbo,Bo,bo@acme.test,yes\n"))
	if err != nil {
		t.Fatalf("sales imports: %v", err)
	}
	if summary.Linked != 1 || summary.Created != 1 || len(summary.Problems) != 0 {
		t.Fatalf("summary = %+v, want ada linked and bo created", summary)
	}
	if len(summary.Notes) != 1 || !strings.Contains(summary.Notes[0].Reason, "name, active") || summary.Notes[0].Username != "ada" {
		t.Fatalf("notes = %+v, want ada's name and active flag noted as differing", summary.Notes)
	}
	if n := liveRecords(t, "ada"); n != 1 {
		t.Fatalf("%d live records of ada, want one", n)
	}
	for _, project := range []uuid.UUID{payments, sales} {
		ada, err := byUsername(t, project, "ada")
		if err != nil {
			t.Fatalf("project %s does not reach ada: %v", project, err)
		}
		if ada.DisplayName != "Ada Lovelace" || !ada.Active {
			t.Fatalf("ada = %+v, want her home project's name and still active", ada)
		}
	}

	again, err := svc.ImportWorkflowUsers(ctx, sales, strings.NewReader("username,display_name,email,active\nada,Ada Lovelace,ada@acme.test,yes\n"))
	if err != nil || again.Linked != 0 || again.Unchanged != 1 || len(again.Notes) != 0 {
		t.Fatalf("importing ada again as she is: %+v %v, want her unchanged and no note", again, err)
	}
}

// TestASyncDeactivatesOnlyItsOwnPeople: a source told to deactivate the
// people it stops naming does not speak for somebody another project brought
// in, so they stay active for every project.
func TestASyncDeactivatesOnlyItsOwnPeople(t *testing.T) {
	t.Setenv("METIS_HTTP_ALLOW_PRIVATE_NETWORKS", "true")
	sync, people, payments := syncFixture(t)
	sales := projectBeside(t, payments)
	if _, err := people.ImportWorkflowUsers(system(t), payments, strings.NewReader("username,active\nada,yes\n")); err != nil {
		t.Fatalf("payments imports ada: %v", err)
	}

	var call int
	directory := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		call++
		if call == 1 {
			_, _ = w.Write([]byte(`[{"username":"ada"},{"username":"bo"}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"username":"cy"}]`))
	}))
	defer directory.Close()
	id, err := sync.SaveSource(system(t), entities.ParticipantSource{
		Project: &entities.Project{ID: sales}, Name: "Sales HR", Kind: "http",
		Config: map[string]any{"url": directory.URL}, OnMissing: entities.OnMissingDeactivate, Enabled: true,
	})
	if err != nil {
		t.Fatalf("save source: %v", err)
	}
	if first, err := sync.SyncSource(system(t), id); err != nil || first.Linked != 1 || first.Created != 1 {
		t.Fatalf("first sync: %+v %v, want ada linked and bo created", first, err)
	}
	summary, err := sync.SyncSource(system(t), id)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if summary.Deactivated != 1 {
		t.Fatalf("deactivated %d, want bo alone", summary.Deactivated)
	}
	ada, err := byUsername(t, payments, "ada")
	if err != nil || !ada.Active {
		t.Fatalf("ada = %+v %v, want her still active: payments brought her in", ada, err)
	}
	bo, err := byUsername(t, sales, "bo")
	if err != nil || bo.Active {
		t.Fatalf("bo = %+v %v, want him deactivated", bo, err)
	}
}
