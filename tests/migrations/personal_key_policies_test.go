package migrations_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database from before short-lived personal keys comes out of step 86 in
// the model's shape, and each live key it had ends thirty days on, while a
// revoked one stays as it was.
func TestThePersonalKeyStepGivesEveryLiveKeyAnEndDate(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE personal_key_policies; ALTER TABLE person_api_keys DROP COLUMN expires_at`, nil); err != nil {
		t.Fatalf("make the database one from before the step: %v", err)
	}
	org, project, person := uuid.New(), uuid.New(), uuid.New()
	live, revoked := uuid.New(), uuid.New()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO organizations (id, name) VALUES ($1, 'Org')`, []any{org}},
		{`INSERT INTO projects (id, name, organization_id) VALUES ($1, 'P', $2)`, []any{project, org}},
		{`INSERT INTO workflow_users (id, project_id, username, active) VALUES ($1, $2, 'ada', true)`, []any{person, project}},
		{`INSERT INTO person_api_keys (id, participant_id, name, prefix, token_hash) VALUES ($1, $2, 'live', 'mpk_a', 'h1')`, []any{live, person}},
		{`INSERT INTO person_api_keys (id, participant_id, name, prefix, token_hash, revoked_at) VALUES ($1, $2, 'gone', 'mpk_b', 'h2', now())`, []any{revoked, person}},
	} {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.args); err != nil {
			t.Fatalf("seed %q: %v", stmt.sql, err)
		}
	}

	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 86) {
		t.Fatalf("result %+v; want step 86 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 86 the schema differs from the model: %v", drift)
	}
	var ends *time.Time
	if err := pool.QueryRow(ctx, "SELECT expires_at FROM person_api_keys WHERE id = $1", live).Scan(&ends); err != nil {
		t.Fatal(err)
	}
	if ends == nil || ends.Before(time.Now().Add(29*24*time.Hour)) || ends.After(time.Now().Add(31*24*time.Hour)) {
		t.Fatalf("the live key ends at %v, want thirty days from now", ends)
	}
	if err := pool.QueryRow(ctx, "SELECT expires_at FROM person_api_keys WHERE id = $1", revoked).Scan(&ends); err != nil || ends != nil {
		t.Fatalf("the revoked key ends at %v (err %v), want none", ends, err)
	}
}
