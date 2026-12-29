package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before inbox apps comes out of step 85 in the model's
// shape, with no inbox apps.
func TestTheInboxAppsStepAddsAnEmptyTable(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE inbox_apps`, nil); err != nil {
		t.Fatalf("make the database one from before inbox apps: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 85) {
		t.Fatalf("result %+v; want step 85 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 85 the schema differs from the model: %v", drift)
	}
	var apps int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM inbox_apps").Scan(&apps); err != nil || apps != 0 {
		t.Fatalf("%d inbox apps after the step (err %v), want 0", apps, err)
	}
}
