package migrations_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/gsoultan/metis/server/repositories/migrations"
	"github.com/gsoultan/metis/server/repositories/model"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2"
)

// A database whose projects each kept their own person fields comes out of
// step 81 in the model's shape, with one field per key in each
// organization. The oldest copy is kept; no value anybody has stops fitting
// it, and nobody comes to read values a copy hid from them.
func TestTheOrganizationPersonFieldsStepKeepsOneFieldPerKey(t *testing.T) {
	pool := testutils.EmptySchema(t)
	ctx := t.Context()
	if _, err := migrations.Run(ctx, pool, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := pool.Exec(ctx, `
ALTER TABLE person_fields DROP CONSTRAINT uq_person_fields_organization_id_key;
ALTER TABLE person_fields ALTER COLUMN organization_id DROP NOT NULL;
ALTER TABLE person_fields ALTER COLUMN project_id SET NOT NULL;
INSERT INTO organizations (name) VALUES ('Acme'), ('Globex');
INSERT INTO projects (name, organization_id) SELECT 'Sales', id FROM organizations WHERE name = 'Acme';
INSERT INTO projects (name, organization_id) SELECT 'Purchasing', id FROM organizations WHERE name = 'Acme';
INSERT INTO projects (name, organization_id) SELECT 'Globex', id FROM organizations WHERE name = 'Globex';
INSERT INTO person_fields (project_id, organization_id, key, label, kind, options, visibility, created_at)
  SELECT p.id, p.organization_id, 'grade', 'Grade', 'choice', '["Staff","Manager"]', '{}', now() - interval '2 days'
    FROM projects p WHERE p.name = 'Sales';
INSERT INTO person_fields (project_id, organization_id, key, label, kind, options, visibility, created_at)
  SELECT p.id, p.organization_id, 'grade', 'Level', 'choice', '["Staff","Director"]', '{"who":"designers","show_in_matches":true}', now() - interval '1 day'
    FROM projects p WHERE p.name = 'Purchasing';
INSERT INTO person_fields (project_id, organization_id, key, label, kind, options, visibility, created_at)
  SELECT p.id, NULL, 'band', 'Band', 'text', '[]', '{"who":"roles","roles":["hr","finance"]}', now() - interval '2 days'
    FROM projects p WHERE p.name = 'Sales';
INSERT INTO person_fields (project_id, organization_id, key, label, kind, options, visibility, created_at)
  SELECT p.id, p.organization_id, 'band', 'Band', 'number', '[]', '{"who":"roles","roles":["hr"]}', now() - interval '1 day'
    FROM projects p WHERE p.name = 'Purchasing';
INSERT INTO person_fields (project_id, organization_id, key, label, kind)
  SELECT p.id, p.organization_id, 'grade', 'Grade', 'text' FROM projects p WHERE p.name = 'Globex'`, nil); err != nil {
		t.Fatalf("make the database one from before organization fields: %v", err)
	}

	result, err := migrations.Run(ctx, pool, migrations.Steps())
	if err != nil {
		t.Fatalf("run the shipped steps: %v", err)
	}
	if !slices.Contains(result.Applied, 81) {
		t.Fatalf("result %+v; want step 81 applied", result)
	}
	want, err := storm.Build(model.All()...)
	if err != nil {
		t.Fatal(err)
	}
	if drift := driftFrom(t, pool, want); len(drift) != 0 {
		t.Fatalf("after step 81 the schema differs from the model: %v", drift)
	}

	type kept struct {
		label, kind, options, visibility string
	}
	read := func(org, key string) kept {
		t.Helper()
		var k kept
		if err := pool.QueryRow(ctx, `
SELECT f.label, f.kind, f.options::text, f.visibility::text
  FROM person_fields f JOIN organizations o ON o.id = f.organization_id
 WHERE o.name = $1 AND f.key = $2`, org, key).Scan(&k.label, &k.kind, &k.options, &k.visibility); err != nil {
			t.Fatalf("read %s's %s: %v", org, key, err)
		}
		return k
	}
	visibility := func(raw string) map[string]any {
		t.Helper()
		out := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	grade := read("Acme", "grade")
	if grade.label != "Grade" || grade.kind != "choice" {
		t.Errorf("Acme's grade is %q, %s; want the oldest copy's Grade, choice", grade.label, grade.kind)
	}
	var options []string
	if err := json.Unmarshal([]byte(grade.options), &options); err != nil || !slices.Equal(options, []string{"Staff", "Manager", "Director"}) {
		t.Errorf("Acme's grade offers %s; want Staff, Manager, Director: every value either copy allowed", grade.options)
	}
	if v := visibility(grade.visibility); v["who"] != "designers" || v["show_in_matches"] != true {
		t.Errorf("Acme's grade is read by %v; want designers, the narrower copy, shown in matches as both copies showed it", v)
	}

	band := read("Acme", "band")
	if band.kind != "text" || band.options != "[]" {
		t.Errorf("Acme's band is %s with %s; want the oldest copy's text, with no options taken from a number", band.kind, band.options)
	}
	if v := visibility(band.visibility); v["who"] != "roles" || len(v["roles"].([]any)) != 1 || v["roles"].([]any)[0] != "hr" {
		t.Errorf("Acme's band is read by %v; want the role both copies let read it, hr", v)
	}

	if globex := read("Globex", "grade"); globex.kind != "text" {
		t.Errorf("Globex's grade is a %s; want its own text field, untouched by Acme's", globex.kind)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM person_fields").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Errorf("%d fields after the step; want 3: Acme's grade and band, Globex's grade", count)
	}

	// A field outlives the project it was made in.
	if _, err := pool.Exec(ctx, "DELETE FROM projects WHERE name = 'Sales'", nil); err != nil {
		t.Fatalf("delete the project grade was made in: %v", err)
	}
	if again := read("Acme", "grade"); again.label != "Grade" {
		t.Errorf("after its project was deleted Acme's grade is %+v", again)
	}
}
