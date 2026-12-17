package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before people could be merged comes out of step 77 in the
// model's shape, with nobody merged.
func TestThePersonMergeStepAddsWhereAMergedRecordWent(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO organizations (name) VALUES ('Acme');
INSERT INTO projects (name, organization_id) SELECT 'Sales', id FROM organizations;
INSERT INTO workflow_users (project_id, organization_id, username, active) SELECT id, organization_id, 'ada', true FROM projects;
ALTER TABLE workflow_users DROP COLUMN merged_into_id`, nil); err != nil {
		t.Fatalf("make the database one from before merges: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 77) {
		t.Fatalf("result %+v; want step 77 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 77 the schema differs from the model: %v", drift)
	}
	var merged int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM workflow_users WHERE merged_into_id IS NOT NULL").Scan(&merged); err != nil || merged != 0 {
		t.Fatalf("%d merged after the step (err %v), want 0", merged, err)
	}
}
