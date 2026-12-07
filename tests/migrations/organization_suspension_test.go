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

// A database made before organizations could be suspended is given the
// columns and the index by step 67, in the shape the model declares, and keeps
// its organizations open.
func TestTheSuspensionStepBringsAnOlderDatabaseToTheModel(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX ix_organizations_suspended;
ALTER TABLE organizations DROP COLUMN suspended_at, DROP COLUMN suspended_by, DROP COLUMN suspension_reason;
INSERT INTO organizations (name) VALUES ('Acme')`, nil); err != nil {
		t.Fatalf("make the database one from before suspension: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 67) {
		t.Fatalf("result %+v; want step 67 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatalf("build the model: %v", err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Errorf("after step 67 the database differs from the model:\n%s", strings.Join(drift, "\n"))
	}
	var suspended int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM organizations WHERE suspended_at IS NOT NULL`).Scan(&suspended); err != nil {
		t.Fatalf("count the suspended: %v", err)
	}
	if suspended != 0 {
		t.Errorf("%d organizations came out of the upgrade suspended", suspended)
	}
}
