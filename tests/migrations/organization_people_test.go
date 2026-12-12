package migrations_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// beforeOrganizationPeople takes a database the shipped model created back to
// how it was before step 75, and puts in it one organization with two
// projects that each have the same person, a team, a field and a directory
// source, and a person who was removed.
const beforeOrganizationPeople = `
DROP TABLE project_people_members;
DROP TABLE project_people_groups;
DROP TABLE project_people_scopes;
ALTER TABLE workflow_users DROP COLUMN organization_id;
ALTER TABLE workflow_groups DROP COLUMN organization_id, DROP COLUMN parent_id, DROP COLUMN kind;
ALTER TABLE workflow_group_memberships DROP COLUMN role, DROP COLUMN main;
ALTER TABLE person_fields DROP COLUMN organization_id;
ALTER TABLE participant_sources DROP COLUMN organization_id;
INSERT INTO organizations (name) VALUES ('Acme'), ('Other');
INSERT INTO projects (name, organization_id) SELECT 'Sales', id FROM organizations WHERE name = 'Acme';
INSERT INTO projects (name, organization_id) SELECT 'Buying', id FROM organizations WHERE name = 'Acme';
INSERT INTO projects (name, organization_id) SELECT 'Elsewhere', id FROM organizations WHERE name = 'Other';
INSERT INTO workflow_users (project_id, username, active) SELECT id, 'budi', true FROM projects;
INSERT INTO workflow_users (project_id, username, active, deleted_at) SELECT id, 'gone', false, now() FROM projects WHERE name = 'Sales';
INSERT INTO workflow_groups (project_id, name) SELECT id, 'finance' FROM projects WHERE name = 'Sales';
INSERT INTO workflow_group_memberships (workflow_user_id, workflow_group_id)
  SELECT u.id, g.id FROM workflow_users u JOIN workflow_groups g ON g.project_id = u.project_id WHERE u.username = 'budi';
INSERT INTO person_fields (project_id, key, label, kind) SELECT id, 'grade', 'Grade', 'text' FROM projects WHERE name = 'Sales';
INSERT INTO participant_sources (project_id, name, kind, config, on_missing, enabled, last_run_created, last_run_updated)
  SELECT id, 'HR', 'http', '{}', 'keep', false, 0, 0 FROM projects WHERE name = 'Buying'`

// A database from before people belonged to the organization comes out of
// step 75 in the model's shape, with every person, group, field and source
// knowing its organization, every project scoped to exactly the people it
// had, and nobody in a group made its head.
func TestTheOrganizationPeopleStepKeepsEveryProjectsPeopleAsTheyWere(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, beforeOrganizationPeople, nil); err != nil {
		t.Fatalf("make the database one from before organization people: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 75) {
		t.Fatalf("result %+v; want step 75 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatalf("build the model: %v", err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Errorf("after step 75 the database differs from the model:\n%s", strings.Join(drift, "\n"))
	}

	checks := []struct {
		name  string
		query string
		want  int
	}{
		{"rows with no organization", `SELECT
  (SELECT count(*) FROM workflow_users WHERE organization_id IS NULL) +
  (SELECT count(*) FROM workflow_groups WHERE organization_id IS NULL) +
  (SELECT count(*) FROM person_fields WHERE organization_id IS NULL) +
  (SELECT count(*) FROM participant_sources WHERE organization_id IS NULL)`, 0},
		{"rows whose organization is not their project's", `SELECT
  (SELECT count(*) FROM workflow_users w JOIN projects p ON p.id = w.project_id WHERE w.organization_id <> p.organization_id) +
  (SELECT count(*) FROM workflow_groups g JOIN projects p ON p.id = g.project_id WHERE g.organization_id <> p.organization_id) +
  (SELECT count(*) FROM person_fields f JOIN projects p ON p.id = f.project_id WHERE f.organization_id <> p.organization_id) +
  (SELECT count(*) FROM participant_sources s JOIN projects p ON p.id = s.project_id WHERE s.organization_id <> p.organization_id)`, 0},
		{"projects not scoped to a picked list", `SELECT count(*) FROM projects p
  WHERE NOT EXISTS (SELECT 1 FROM project_people_scopes s WHERE s.project_id = p.id AND s.mode = 'picked')`, 0},
		{"people a project had and is not given", `SELECT count(*) FROM workflow_users w WHERE w.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM project_people_members m WHERE m.project_id = w.project_id AND m.workflow_user_id = w.id)`, 0},
		{"people a project is given and did not have", `SELECT count(*) FROM project_people_members m
  JOIN workflow_users w ON w.id = m.workflow_user_id WHERE w.project_id <> m.project_id OR w.deleted_at IS NOT NULL`, 0},
		{"people on a project's list", `SELECT count(*) FROM project_people_members`, 3},
		{"heads or main groups", `SELECT count(*) FROM workflow_group_memberships WHERE role <> 'member' OR main`, 0},
		{"groups given a parent or a kind", `SELECT count(*) FROM workflow_groups WHERE parent_id IS NOT NULL OR kind IS NOT NULL`, 0},
	}
	for _, c := range checks {
		var got int
		if err := pool.QueryRow(ctx, c.query).Scan(&got); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: %d; want %d", c.name, got, c.want)
		}
	}
}

// Running step 75 again, as the step that moves reads to the organization
// will for rows written in between, changes nothing it already did and fills
// what was added since.
func TestTheOrganizationPeopleStepCanRunAgain(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, migrations.Steps()); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organizations (name) VALUES ('Acme');
INSERT INTO projects (name, organization_id) SELECT 'Sales', id FROM organizations;
INSERT INTO workflow_users (project_id, username, active) SELECT id, 'budi', true FROM projects`, nil); err != nil {
		t.Fatalf("write a person the way this release does, with no organization: %v", err)
	}
	step := stepNumbered(t, 75)
	for range 2 {
		if err := step.Run(ctx, pool); err != nil {
			t.Fatalf("run step 75 again: %v", err)
		}
	}
	var unscoped, listed int
	if err := pool.QueryRow(ctx, `SELECT
  (SELECT count(*) FROM workflow_users WHERE organization_id IS NULL),
  (SELECT count(*) FROM project_people_members)`).Scan(&unscoped, &listed); err != nil {
		t.Fatalf("read: %v", err)
	}
	if unscoped != 0 || listed != 1 {
		t.Errorf("after running again: %d people with no organization, %d on lists; want 0 and 1", unscoped, listed)
	}
}

func stepNumbered(t *testing.T, version int64) migrations.Migration {
	t.Helper()
	for _, step := range migrations.Steps() {
		if step.Version == version {
			return step
		}
	}
	t.Fatalf("no shipped step %d", version)
	return migrations.Migration{}
}
