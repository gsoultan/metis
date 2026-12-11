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

// A database made before people had fields is given the table, the columns
// and the index by step 70, in the shape the model declares, and its people
// come out of it with no field set.
func TestThePersonFieldsStepBringsAnOlderDatabaseToTheModel(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE person_fields;
DROP INDEX ix_process_instances_started_by;
ALTER TABLE process_instances DROP COLUMN started_by;
ALTER TABLE workflow_users DROP COLUMN fields;
INSERT INTO organizations (name) VALUES ('Acme');
INSERT INTO projects (name, organization_id) SELECT 'Sales', id FROM organizations;
INSERT INTO workflow_users (project_id, username, active) SELECT id, 'budi', true FROM projects`, nil); err != nil {
		t.Fatalf("make the database one from before person fields: %v", err)
	}
	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 70) {
		t.Fatalf("result %+v; want step 70 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatalf("build the model: %v", err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Errorf("after step 70 the database differs from the model:\n%s", strings.Join(drift, "\n"))
	}
	var fields string
	if err := pool.QueryRow(ctx, `SELECT fields::text FROM workflow_users WHERE username = 'budi'`).Scan(&fields); err != nil {
		t.Fatalf("read budi's fields: %v", err)
	}
	if fields != "{}" {
		t.Errorf("budi came out of the upgrade with fields %s; want {}", fields)
	}
}
