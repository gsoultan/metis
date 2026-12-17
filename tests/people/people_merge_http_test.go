package people_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

func (w world) merge(t *testing.T, keep uuid.UUID, merge []uuid.UUID, dryRun bool) (int, entities.PeopleMergeResult, string) {
	t.Helper()
	path := "/api/v1/organizations/" + w.org.String() + "/people/merge"
	if dryRun {
		path += "?dry_run=true"
	}
	code, raw := w.do(t, http.MethodPost, path, w.userToken, map[string]any{"keep": keep, "merge": merge})
	var out entities.PeopleMergeResult
	_ = json.Unmarshal([]byte(raw), &out)
	return code, out, raw
}

// legacyPersonIn writes a second record of somebody straight into a project,
// as projects kept people before an organization's people were one list. An
// import no longer makes one: it finds the person the organization has.
func (w world) legacyPersonIn(t *testing.T, project uuid.UUID, username string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		`INSERT INTO workflow_users (project_id, organization_id, username, active) VALUES ($1, $2, $3, true) RETURNING id`,
		project, w.org, username).Scan(&id); err != nil {
		t.Fatalf("seed a second %s: %v", username, err)
	}
	w.exec(t, "INSERT INTO project_people_members (project_id, workflow_user_id) VALUES ($1, $2)", project, id)
	return id
}

func (w world) scalar(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var out *string
	if err := w.conn.Main().QueryRow(t.Context(), sql, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if out == nil {
		return ""
	}
	return *out
}

// TestTwoRecordsOfOnePersonAreMergedIntoOne: the same person made in two
// projects becomes one. A dry run says what will happen and changes nothing;
// the merge keeps the kept record's values, fills what it lacks, moves the
// other's groups, projects and devices to it, and an import that names the
// merged record again lands on the kept one instead of bringing it back.
func TestTwoRecordsOfOnePersonAreMergedIntoOne(t *testing.T) {
	w := newWorld(t)
	sales := w.newProject(t, w.org, "Sales")
	keep := w.personIn(t, w.project, "ada")
	other := w.legacyPersonIn(t, sales, "ada")
	w.exec(t, "UPDATE workflow_users SET email = 'ada@acme.test' WHERE id = $1", keep)
	w.exec(t, "UPDATE workflow_users SET email = 'ada@sales.test', external_id = 'E-1', fields = '{\"grade\":\"7\"}' WHERE id = $1", other)
	closers := w.newOrgGroup(t, "Closers")
	w.exec(t, "INSERT INTO workflow_group_memberships (workflow_group_id, workflow_user_id, role, main) VALUES ($1, $2, 'head', true)", closers, other)
	w.exec(t, `INSERT INTO person_devices (project_id, participant_id, token, token_hash, platform, label)
		VALUES ($1, $2, 'tok', 'hash-merge-1', 'ios', 'Phone')`, sales, other)

	code, plan, raw := w.merge(t, keep, []uuid.UUID{other}, true)
	if code != http.StatusOK || plan.Applied || plan.Projects != 1 || plan.Groups != 1 || plan.Devices != 1 ||
		!slices.Contains(plan.Filled, "external_id") || !slices.Contains(plan.Filled, "field:grade") || !slices.Contains(plan.Dropped, "email") {
		t.Fatalf("dry run: %d %s", code, raw)
	}
	if w.removed(t, other) {
		t.Fatal("a dry run merged")
	}

	code, done, raw := w.merge(t, keep, []uuid.UUID{other}, false)
	if code != http.StatusOK || !done.Applied {
		t.Fatalf("merge: %d %s", code, raw)
	}
	if !w.removed(t, other) || w.scalar(t, "SELECT merged_into_id::text FROM workflow_users WHERE id = $1", other) != keep.String() {
		t.Fatal("the merged record is not marked as merged into the kept one")
	}
	if got := w.scalar(t, "SELECT email || '/' || external_id || '/' || (fields->>'grade') FROM workflow_users WHERE id = $1", keep); got != "ada@acme.test/E-1/7" {
		t.Fatalf("kept record = %q, want its own email with the external id and grade filled in", got)
	}
	if !slices.Contains(w.usernamesIn(t, sales), "ada") {
		t.Fatal("sales no longer reaches ada")
	}
	if got := w.scalar(t, "SELECT role || '/' || main::text FROM workflow_group_memberships WHERE workflow_group_id = $1 AND workflow_user_id = $2", closers, keep); got != "head/true" {
		t.Fatalf("kept record in closers = %q, want head and main", got)
	}
	if got := w.scalar(t, "SELECT participant_id::text FROM person_devices WHERE token_hash = 'hash-merge-1'"); got != keep.String() {
		t.Fatalf("the device belongs to %s, want the kept record", got)
	}

	t.Run("an import naming the merged record lands on the kept one, whose home decides her name", func(t *testing.T) {
		created, err := pg.NewWorkflowUserRepository(w.conn).Upsert(entities.WithSystemContext(t.Context()), entities.WorkflowUser{
			Project: &entities.Project{ID: sales}, Username: "ada", DisplayName: "Ada Lovelace", Active: true,
		})
		if err != nil || created {
			t.Fatalf("reimport: created=%v err=%v, want an update", created, err)
		}
		if !w.removed(t, other) {
			t.Fatal("the import brought the merged record back")
		}
		if got := w.scalar(t, "SELECT display_name FROM workflow_users WHERE id = $1", keep); got != "" {
			t.Fatalf("kept record's name = %q, want it left as her home project has it", got)
		}
		var live int
		if err := w.conn.Main().QueryRow(t.Context(),
			"SELECT count(*) FROM workflow_users WHERE username = 'ada' AND deleted_at IS NULL").Scan(&live); err != nil || live != 1 {
			t.Fatalf("%d live adas (err %v), want 1", live, err)
		}
	})

	t.Run("records with different usernames are not merged", func(t *testing.T) {
		bo := w.personIn(t, sales, "bo")
		if code, _, raw := w.merge(t, keep, []uuid.UUID{bo}, false); code != http.StatusBadRequest {
			t.Fatalf("merge ada and bo: %d %s, want 400", code, raw)
		}
	})

	t.Run("another organization's person is not found", func(t *testing.T) {
		if code, _, raw := w.merge(t, keep, []uuid.UUID{uuid.Must(uuid.NewV7())}, false); code != http.StatusNotFound {
			t.Fatalf("merge a stranger: %d %s, want 404", code, raw)
		}
	})
}
