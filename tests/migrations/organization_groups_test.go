package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database whose groups all had to name a project comes out of step 76 in
// the model's shape, with its groups where they were, and takes a group that
// belongs to the organization alone.
func TestTheOrganizationGroupsStepLetsAGroupBelongToNoProject(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO organizations (name) VALUES ('Acme');
INSERT INTO projects (name, organization_id) SELECT 'Sales', id FROM organizations;
INSERT INTO workflow_groups (project_id, organization_id, name) SELECT id, organization_id, 'finance' FROM projects;
ALTER TABLE workflow_groups ALTER COLUMN project_id SET NOT NULL`, nil); err != nil {
		t.Fatalf("make the database one from before organization groups: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 76) {
		t.Fatalf("result %+v; want step 76 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 76 the schema differs from the model: %v", drift)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO workflow_groups (organization_id, name) SELECT id, 'board' FROM organizations`, nil); err != nil {
		t.Fatalf("a group with no project was refused: %v", err)
	}
	var kept int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM workflow_groups WHERE project_id IS NOT NULL").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 1 {
		t.Fatalf("%d groups still in their project; want 1", kept)
	}
}
