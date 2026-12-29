package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before the notification sweep, the organizations'
// retention periods and the audit archive comes out of steps 89 to 91 in the
// model's shape.
func TestTheRetentionStepsBringAnOlderDatabaseToTheModel(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX ix_notifications_unlinked_created; DROP TABLE organization_retention; DROP TABLE archived_audit_parts`, nil); err != nil {
		t.Fatalf("make the database one from before the steps: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 89) || !slices.Contains(result.Applied, 90) || !slices.Contains(result.Applied, 91) {
		t.Fatalf("result %+v; want steps 89 to 91 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after steps 89 to 91 the schema differs from the model: %v", drift)
	}
}
