package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before people could be shared with another organization
// comes out of step 78 in the model's shape, with nobody shared.
func TestThePersonSharesStepAddsAnEmptyTable(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE person_shares`, nil); err != nil {
		t.Fatalf("make the database one from before shares: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 78) {
		t.Fatalf("result %+v; want step 78 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 78 the schema differs from the model: %v", drift)
	}
	var shares int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM person_shares").Scan(&shares); err != nil || shares != 0 {
		t.Fatalf("%d shares after the step (err %v), want 0", shares, err)
	}
}
