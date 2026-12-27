package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before an organization recorded its own id for somebody
// shared with it comes out of step 82 in the model's shape, every share
// with no id yet.
func TestThePersonShareExternalIDStepAddsAnEmptyColumn(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX ux_person_shares_to_external_id; ALTER TABLE person_shares DROP COLUMN external_id, DROP COLUMN email`, nil); err != nil {
		t.Fatalf("make the database one from before the column: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 82) {
		t.Fatalf("result %+v; want step 82 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 82 the schema differs from the model: %v", drift)
	}
}
