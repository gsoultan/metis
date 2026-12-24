package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before positions and roles comes out of step 79 in the
// model's shape, its memberships kept as positions with no title and no
// manager, and nobody holding a role.
func TestThePositionsAndRolesStepBringsAnOlderDatabaseToTheModel(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	const before = `
DROP TABLE workflow_user_roles;
DROP TABLE workflow_roles;
ALTER TABLE workflow_group_memberships DROP COLUMN title, DROP COLUMN reports_to_id,
    DROP COLUMN valid_from, DROP COLUMN valid_until;`
	if _, err := pool.Exec(ctx, before, nil); err != nil {
		t.Fatalf("make the database one from before positions: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 79) {
		t.Fatalf("result %+v; want step 79 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 79 the schema differs from the model: %v", drift)
	}
}
