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

// TestAnImportAsksBeforeLinkingSomebodySharedWithTheOrganization: a row
// with the username or home email of somebody another organization shares
// with this one is only a hint. The check asks, an import without an answer
// leaves the row out, and an import that confirms it links the row to them,
// recording the organization's own ID and email for them on the share. After
// that either finds them with no question. It never makes a second record of
// them and never changes who they are.
func TestAnImportAsksBeforeLinkingSomebodySharedWithTheOrganization(t *testing.T) {
	people, project, ada := sharedFixture(t)
	const first = "external_id,username,display_name,email,groups,active\n" +
		"G-7,ada,Ada L.,ada.lovelace@ours.test,board,yes\n" +
		"G-8,cy,Cy,cy@ours.test,,yes\n"

	check, err := people.CheckDirectoryImport(system(t), project, entities.DirectoryImport{Kind: "csv", CSV: []byte(first)})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if check.Counts["confirm"] != 1 || check.Counts["new"] != 1 || check.Counts["shared"] != 0 {
		t.Fatalf("check counts %v, want ada to confirm and cy new", check.Counts)
	}
	row := check.Rows[0]
	if row.Outcome != "confirm" || row.Candidate == nil || row.Candidate.ID != ada || !row.Candidate.SameUsername ||
		row.Candidate.From.Name != "Globex" || !strings.Contains(row.Detail, "same username as Ada Lovelace, shared from Globex") {
		t.Fatalf("check row %+v (candidate %+v), want ada offered by username", row, row.Candidate)
	}

	unanswered := importCSV(t, people, project, first)
	if unanswered.Confirm != 1 || unanswered.Shared != 0 || unanswered.Created != 1 || len(unanswered.Problems) != 1 ||
		!strings.Contains(unanswered.Problems[0].Reason, "confirm whether this is them") {
		t.Fatalf("summary %+v, want ada left out and asked about, cy made", unanswered)
	}
	if reaches(t, people, project, "ada") || liveRecords(t, "ada") != 1 {
		t.Fatal("an unanswered row linked ada, or made a second ada")
	}

	confirmed, err := people.ImportDirectory(system(t), project, entities.DirectoryImport{Kind: "csv", CSV: []byte(first),
		Confirmations: []entities.SharedConfirmation{{Username: "ada", PersonID: ada, Same: true}}})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if confirmed.Shared != 1 || confirmed.Confirm != 0 || len(confirmed.Problems) != 0 {
		t.Fatalf("summary %+v, want ada linked", confirmed)
	}
	if len(confirmed.Notes) != 1 || !strings.Contains(confirmed.Notes[0].Reason, "the name differs from their record in Globex") {
		t.Fatalf("notes %+v, want only her name noted: each organization has its own email", confirmed.Notes)
	}
	if got := scalarOf(t, "SELECT display_name FROM workflow_users WHERE id = $1", ada); got != "Ada Lovelace" {
		t.Fatalf("ada's name is %q, want her home record's", got)
	}
	if got := scalarOf(t, "SELECT email FROM workflow_users WHERE id = $1", ada); got != "ada@globex.test" {
		t.Fatalf("ada's home email is %q, want it untouched", got)
	}
	if got := scalarOf(t, "SELECT external_id || ' ' || email FROM person_shares WHERE workflow_user_id = $1", ada); got != "G-7 ada.lovelace@ours.test" {
		t.Fatalf("the share records %q, want the organization's own ID and email for ada", got)
	}
	if got := scalarOf(t, `SELECT g.name FROM workflow_group_memberships m JOIN workflow_groups g ON g.id = m.workflow_group_id
		WHERE m.workflow_user_id = $1`, ada); got != "board" {
		t.Fatalf("ada is in %q, want the board the row named", got)
	}
	if !reaches(t, people, project, "ada") {
		t.Fatal("the project does not reach ada after the import")
	}

	// Renamed in the organization's directory: the ID it recorded still
	// finds her and records her new address, and with no ID column, that
	// address does.
	for _, csv := range []string{"external_id,username,email\nG-7,lovelace,a@ours.test\n", "username,email\nlove,A@ours.test\n"} {
		again := importCSV(t, people, project, csv)
		if again.Shared != 1 || again.Created != 0 || again.Confirm != 0 || len(again.Problems) != 0 {
			t.Fatalf("import of %q: %+v, want ada found with no question", csv, again)
		}
	}
	if liveRecords(t, "ada") != 1 || liveRecords(t, "lovelace") != 0 || liveRecords(t, "love") != 0 {
		t.Fatal("a renamed row made a second record of ada")
	}
}

// TestSomebodyElseWithASharedPersonsEmailIsImportedAsNew: "no" to a row
// that only has a shared person's home email brings it in as a new person
// of the organization; the shared person is left as they were.
func TestSomebodyElseWithASharedPersonsEmailIsImportedAsNew(t *testing.T) {
	people, project, ada := sharedFixture(t)
	summary, err := people.ImportDirectory(system(t), project, entities.DirectoryImport{Kind: "csv",
		CSV:           []byte("username,email\nadam,ada@globex.test\n"),
		Confirmations: []entities.SharedConfirmation{{Username: "adam", PersonID: ada, Same: false}}})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if summary.Created != 1 || summary.Shared != 0 || len(summary.Problems) != 0 {
		t.Fatalf("summary %+v, want adam made", summary)
	}
	if reaches(t, people, project, "ada") || liveRecords(t, "adam") != 1 {
		t.Fatal("want adam made and ada not linked")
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
	// A sync has nobody to ask, so it never links ada on her username: it
	// leaves her out and says she needs a decision.
	if first, err := sync.SyncSource(system(t), id); err != nil || first.Confirm != 1 || first.Shared != 0 {
		t.Fatalf("first sync %+v, %v; want ada asked about", first, err)
	}
	if got := scalarOf(t, "SELECT last_run_detail FROM participant_sources WHERE id = $1", id); !strings.Contains(got, "1 may be people shared with the organization and need a decision") {
		t.Fatalf("the source's last run says %q, want ada's decision named", got)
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

// TestAnImportKeepsTheFieldsItGivesASharedPerson: the person-field values a
// row gives somebody shared with the organization are the organization's own
// for them, kept on the share; their home record's are left as they are.
func TestAnImportKeepsTheFieldsItGivesASharedPerson(t *testing.T) {
	_, _, ada := sharedFixture(t)
	conn := connOf(t)
	project := uuid.UUID{}
	if err := conn.Main().QueryRow(system(t), "SELECT id FROM projects WHERE name = 'Payments'").Scan(&project); err != nil {
		t.Fatalf("project: %v", err)
	}
	people := impl.NewWorkflowUserService(pg.NewWorkflowUserRepository(conn),
		impl.WithPersonFields(pg.NewPersonFieldRepository(conn), pg.NewPeopleDirectoryRepository(conn)),
		impl.WithSharedPersonLinks(pg.NewSharedPersonLinkRepository(conn)))
	if _, err := people.SavePersonField(system(t), project, entities.PersonField{Key: "grade", Label: "Grade", Kind: entities.PersonFieldText}, "dana"); err != nil {
		t.Fatalf("define grade: %v", err)
	}

	summary, err := people.ImportDirectory(system(t), project, entities.DirectoryImport{Kind: "csv",
		CSV:           []byte("username,email,grade\nada,ada.l@ours.test,Director\n"),
		Mapping:       map[string]string{"field.grade": "grade"},
		Confirmations: []entities.SharedConfirmation{{Username: "ada", PersonID: ada, Same: true}}})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if summary.Shared != 1 || len(summary.Problems) != 0 {
		t.Fatalf("summary %+v, want ada linked", summary)
	}
	for _, note := range summary.Notes {
		if strings.Contains(note.Reason, "field") {
			t.Fatalf("note %q: the fields were applied, so nothing about them is noted", note.Reason)
		}
	}
	if got := scalarOf(t, "SELECT fields->>'grade' FROM person_shares WHERE workflow_user_id = $1", ada); got != "Director" {
		t.Fatalf("the share keeps grade %q, want Director", got)
	}
	if got := scalarOf(t, "SELECT fields->>'grade' FROM workflow_users WHERE id = $1", ada); got != "" {
		t.Fatalf("ada's home record got grade %q, want it untouched", got)
	}
}
