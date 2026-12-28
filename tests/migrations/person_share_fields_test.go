package migrations_test

import (
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database whose shares keep no values of their own comes out of step 83
// in the model's shape, with every share keeping none yet.
func TestThePersonShareFieldsStepGivesEveryShareNoValues(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `
ALTER TABLE person_shares DROP COLUMN fields;
INSERT INTO organizations (id, name) VALUES ('00000000-0000-0000-0000-0000000000a1', 'Acme'), ('00000000-0000-0000-0000-0000000000b1', 'Globex');
INSERT INTO projects (id, name, organization_id) VALUES ('00000000-0000-0000-0000-0000000000d1', 'Sales', '00000000-0000-0000-0000-0000000000a1');
INSERT INTO workflow_users (id, project_id, organization_id, username, active)
VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000d1', '00000000-0000-0000-0000-0000000000a1', 'ada', true);
INSERT INTO person_shares (workflow_user_id, from_organization_id, to_organization_id, shared_by, accepted_by, accepted_at)
VALUES ('00000000-0000-0000-0000-0000000000c1', '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-0000000000b1', 'dana', 'gina', now());
`, nil); err != nil {
		t.Fatalf("make the database one from before: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 83) {
		t.Fatalf("result %+v; want step 83 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 83 the schema differs from the model: %v", drift)
	}
	var fields string
	if err := pool.QueryRow(ctx, "SELECT fields::text FROM person_shares").Scan(&fields); err != nil || fields != "{}" {
		t.Fatalf("the share keeps %q (err %v), want {}", fields, err)
	}
}
