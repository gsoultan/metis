package userimport_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/domains/services/impl"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// sharedFixture is the import fixture's project, a service that matches
// people shared with its organization, and ada: Globex's, shared with the
// project's organization and accepted.
func sharedFixture(t *testing.T) (contracts.WorkflowUserService, uuid.UUID, uuid.UUID) {
	t.Helper()
	_, _, project := fixture(t)
	conn := connOf(t)
	var ada uuid.UUID
	if err := conn.Main().QueryRow(system(t), `
WITH globex AS (INSERT INTO organizations (name) VALUES ('Globex') RETURNING id),
     hr AS (INSERT INTO projects (organization_id, name) SELECT id, 'HR' FROM globex RETURNING id, organization_id),
     ada AS (INSERT INTO workflow_users (project_id, organization_id, username, display_name, email, active)
             SELECT id, organization_id, 'ada', 'Ada Lovelace', 'ada@globex.test', true FROM hr RETURNING id, organization_id)
INSERT INTO person_shares (workflow_user_id, from_organization_id, to_organization_id, shared_by, accepted_by, accepted_at)
SELECT ada.id, ada.organization_id, p.organization_id, 'gina', 'pat', now() FROM ada, projects p WHERE p.id = $1
RETURNING workflow_user_id`, project).Scan(&ada); err != nil {
		t.Fatalf("share ada from globex: %v", err)
	}
	people := impl.NewWorkflowUserService(pg.NewWorkflowUserRepository(conn),
		impl.WithSharedPersonLinks(pg.NewSharedPersonLinkRepository(conn)))
	return people, project, ada
}

func importCSV(t *testing.T, people contracts.WorkflowUserService, project uuid.UUID, csv string) entities.ImportSummary {
	t.Helper()
	summary, err := people.ImportDirectory(system(t), project, entities.DirectoryImport{Kind: "csv", CSV: []byte(csv)})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return summary
}

func scalarOf(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var out *string
	if err := connOf(t).Main().QueryRow(system(t), sql, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if out == nil {
		return ""
	}
	return *out
}

// TestAnImportFindsSomebodySharedWithTheOrganization: a row naming somebody
// another organization shares with this one reaches them, the first time by
// email, and after that by the organization's own id for them, recorded on
// the share. It puts them on the project's list and in its groups, never
// makes a second record of them, and never changes who they are: the import
// says where the row disagreed with their home record.
func TestAnImportFindsSomebodySharedWithTheOrganization(t *testing.T) {
	people, project, ada := sharedFixture(t)
	const first = "external_id,username,display_name,email,groups,active\n" +
		"G-7,ada.l,Ada L.,ADA@globex.test,board,yes\n" +
		"G-8,cy,Cy,cy@acme.test,,yes\n"

	check, err := people.CheckDirectoryImport(system(t), project, entities.DirectoryImport{Kind: "csv", CSV: []byte(first)})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if check.Counts["shared"] != 1 || check.Counts["new"] != 1 {
		t.Fatalf("check counts %v, want ada shared and cy new", check.Counts)
	}
	if row := check.Rows[0]; row.Outcome != "shared" || row.Username != "ada" ||
		!strings.Contains(row.Detail, "shared from Globex, matched by email") || !strings.Contains(row.Detail, "username, name differs") {
		t.Fatalf("check row %+v, want ada shared from Globex by email, her username and name noted", row)
	}

	summary := importCSV(t, people, project, first)
	if summary.Shared != 1 || summary.Created != 1 || len(summary.Problems) != 0 || summary.Groups != 1 {
		t.Fatalf("summary %+v, want ada matched, cy made and the board group made", summary)
	}
	if len(summary.Notes) != 1 || summary.Notes[0].Username != "ada" || !strings.Contains(summary.Notes[0].Reason, "record in Globex") {
		t.Fatalf("notes %+v, want what differed from ada's home record", summary.Notes)
	}
	if n := liveRecords(t, "ada"); n != 1 || liveRecords(t, "ada.l") != 0 {
		t.Fatalf("%d live records of ada, want her one, and none of ada.l", n)
	}
	if got := scalarOf(t, "SELECT display_name FROM workflow_users WHERE id = $1", ada); got != "Ada Lovelace" {
		t.Fatalf("ada's name is %q, want her home record's", got)
	}
	if got := scalarOf(t, "SELECT external_id FROM person_shares WHERE workflow_user_id = $1", ada); got != "G-7" {
		t.Fatalf("the share records %q, want the organization's id for ada", got)
	}
	if got := scalarOf(t, `SELECT g.name FROM workflow_group_memberships m JOIN workflow_groups g ON g.id = m.workflow_group_id
		WHERE m.workflow_user_id = $1`, ada); got != "board" {
		t.Fatalf("ada is in %q, want the board the row named", got)
	}
	if !reaches(t, people, project, "ada") {
		t.Fatal("the project does not reach ada after the import")
	}

	// Renamed and readdressed in the organization's directory: the id it
	// recorded still finds her.
	again := importCSV(t, people, project, "external_id,username,email\nG-7,lovelace,ada@acme.test\n")
	if again.Shared != 1 || again.Created != 0 || len(again.Problems) != 0 {
		t.Fatalf("second import %+v, want ada matched by her id", again)
	}
	if n := liveRecords(t, "ada"); n != 1 || liveRecords(t, "lovelace") != 0 {
		t.Fatalf("%d live records of ada after the rename, want one", n)
	}
}

// TestAWriteOfASharedPersonsNameLinksThem: anything that writes a person by
// username, such as bringing a user's account into People, reaches the
// shared person of that name rather than making a second.
func TestAWriteOfASharedPersonsNameLinksThem(t *testing.T) {
	_, project, ada := sharedFixture(t)
	created, err := pg.NewWorkflowUserRepository(connOf(t)).Upsert(system(t), entities.WorkflowUser{
		Project: &entities.Project{ID: project}, Username: "ada", DisplayName: "Someone Else", Active: false,
	})
	if err != nil || created {
		t.Fatalf("upsert ada: created %v, %v; want her linked", created, err)
	}
	if n := liveRecords(t, "ada"); n != 1 {
		t.Fatalf("%d live records of ada, want one", n)
	}
	if got := scalarOf(t, "SELECT display_name FROM workflow_users WHERE id = $1", ada); got != "Ada Lovelace" {
		t.Fatalf("ada's name is %q, want her home record's", got)
	}
}

// TestASyncNeverDeactivatesASharedPerson: a source that stops naming
// somebody shared with the organization does not speak for them. Before,
// the sync wrote them inactive as a person of this organization, which made
// a second, inactive record of their name.
func TestASyncNeverDeactivatesASharedPerson(t *testing.T) {
	t.Setenv("METIS_HTTP_ALLOW_PRIVATE_NETWORKS", "true")
	_, project, ada := sharedFixture(t)
	var call int
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		call++
		if call == 1 {
			_, _ = w.Write([]byte(`[{"username":"ada"},{"username":"bob"}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"username":"bob"}]`))
	}))
	defer feed.Close()

	conn := connOf(t)
	directory := pg.NewWorkflowUserRepository(conn)
	people := impl.NewWorkflowUserService(directory, impl.WithSharedPersonLinks(pg.NewSharedPersonLinkRepository(conn)))
	sync := impl.NewParticipantSyncService(pg.NewParticipantSourceRepository(conn), impl.WorkflowUserServiceFor(people), directory, impl.NewNoOpLocker())
	id, err := sync.SaveSource(system(t), entities.ParticipantSource{
		Project: &entities.Project{ID: project}, Name: "HR", Kind: "http",
		Config: map[string]any{"url": feed.URL}, OnMissing: entities.OnMissingDeactivate, Enabled: true,
	})
	if err != nil {
		t.Fatalf("save source: %v", err)
	}
	if first, err := sync.SyncSource(system(t), id); err != nil || first.Shared != 1 {
		t.Fatalf("first sync %+v, %v; want ada matched", first, err)
	}
	second, err := sync.SyncSource(system(t), id)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if second.Deactivated != 0 {
		t.Fatalf("second sync deactivated %d, want nobody", second.Deactivated)
	}
	if n := liveRecords(t, "ada"); n != 1 {
		t.Fatalf("%d live records of ada, want her one", n)
	}
	if got := scalarOf(t, "SELECT active::text FROM workflow_users WHERE id = $1", ada); got != "true" {
		t.Fatalf("ada active = %s, want her home's", got)
	}
	if got := scalarOf(t, "SELECT synced_from_id::text FROM workflow_users WHERE id = $1", ada); got != "" {
		t.Fatalf("ada's home record says a sync of another organization wrote her: %s", got)
	}
}

func reaches(t *testing.T, people contracts.WorkflowUserService, project uuid.UUID, username string) bool {
	t.Helper()
	listed, err := people.ListWorkflowUsers(system(t), project, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, p := range listed {
		if p.Username == username {
			return true
		}
	}
	return false
}
