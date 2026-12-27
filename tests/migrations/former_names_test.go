package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before renamed people and groups kept their former names
// comes out of step 84 in the model's shape, with no former names.
func TestTheFormerNamesStepAddsAnEmptyTable(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE former_names`, nil); err != nil {
		t.Fatalf("make the database one from before former names: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 84) {
		t.Fatalf("result %+v; want step 84 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 84 the schema differs from the model: %v", drift)
	}
	var names int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM former_names").Scan(&names); err != nil || names != 0 {
		t.Fatalf("%d former names after the step (err %v), want 0", names, err)
	}
}
