package migrations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/gsoultan/storm/v2/runtime"
)

// organizationPersonFieldsVersion makes the person fields the
// organization's: one list its projects share, a key unique within it.
//
// A person is the organization's, with one set of values. Two projects that
// each defined a "grade" were already reading and writing the same value
// under two definitions.
const organizationPersonFieldsVersion = 81

// organizationPersonFieldsFill gives every field its project's organization,
// as step 75 did. A field saved since has one; this is for any that has not.
const organizationPersonFieldsFill = `
SET LOCAL lock_timeout = '2s';
LOCK TABLE "person_fields" IN SHARE ROW EXCLUSIVE MODE;
UPDATE "person_fields" f SET "organization_id" = p."organization_id"
  FROM "projects" p WHERE p."id" = f."project_id" AND f."organization_id" IS NULL;
`

// organizationPersonFieldsDuplicates reads the fields that share a key with
// another of their organization's, oldest first. Every column is read as
// text, so nothing here depends on how the driver encodes a uuid or jsonb.
const organizationPersonFieldsDuplicates = `
SELECT f."id"::text, f."organization_id"::text, f."key", f."kind", f."options"::text, f."visibility"::text
  FROM "person_fields" f
 WHERE EXISTS (SELECT 1 FROM "person_fields" o
                WHERE o."organization_id" = f."organization_id" AND o."key" = f."key" AND o."id" <> f."id")
 ORDER BY f."organization_id", f."key", f."created_at", f."id"
`

// organizationPersonFieldsDDL is the shape the model declares. The field
// outlives the project it was made in, so that project's foreign key now
// clears rather than deletes. The project's own unique constraint stays: the
// organization's implies it, and a replica still on the release before
// upserts on it.
const organizationPersonFieldsDDL = `
ALTER TABLE "person_fields" ALTER COLUMN "organization_id" SET NOT NULL;
ALTER TABLE "person_fields" ALTER COLUMN "project_id" DROP NOT NULL;
ALTER TABLE "person_fields" DROP CONSTRAINT IF EXISTS "fk_person_fields_project_id";
ALTER TABLE "person_fields" ADD CONSTRAINT "fk_person_fields_project_id" FOREIGN KEY ("project_id") REFERENCES "projects" ("id") ON DELETE SET NULL;
DO $$ BEGIN
IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_person_fields_organization_id_key'
               AND conrelid = 'person_fields'::regclass) THEN
ALTER TABLE "person_fields" ADD CONSTRAINT "uq_person_fields_organization_id_key" UNIQUE ("organization_id", "key");
END IF;
END $$;
`

// storedField is one row of person_fields as the merge reads it.
type storedField struct {
	id, organization, key, kind string
	options                     []string
	visibility                  storedVisibility
}

// storedVisibility is the visibility column, as entities.FieldVisibility
// writes it. Copied rather than imported: a migration is the schema of its
// day, and must not change when the domain does.
type storedVisibility struct {
	Who           string   `json:"who,omitzero"`
	Roles         []string `json:"roles,omitzero"`
	ShowInMatches bool     `json:"show_in_matches,omitzero"`
}

func addOrganizationPersonFields(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, organizationPersonFieldsFill, nil); err != nil {
		return fmt.Errorf("give every person field its organization: %w", err)
	}
	duplicates, err := readDuplicateFields(ctx, ex)
	if err != nil {
		return err
	}
	for _, same := range groupByOrganizationKey(duplicates) {
		keep, drop := mergeFields(same)
		options, err := json.Marshal(keep.options)
		if err != nil {
			return fmt.Errorf("encode the options of %q: %w", keep.key, err)
		}
		visibility, err := json.Marshal(keep.visibility)
		if err != nil {
			return fmt.Errorf("encode who may read %q: %w", keep.key, err)
		}
		if _, err := ex.Exec(ctx, `UPDATE "person_fields" SET "options" = $1::jsonb, "visibility" = $2::jsonb, "updated_at" = now() WHERE "id" = $3::uuid`,
			[]any{string(options), string(visibility), keep.id}); err != nil {
			return fmt.Errorf("merge the organization's fields %q: %w", keep.key, err)
		}
		for _, id := range drop {
			if _, err := ex.Exec(ctx, `DELETE FROM "person_fields" WHERE "id" = $1::uuid`, []any{id}); err != nil {
				return fmt.Errorf("remove a merged copy of %q: %w", keep.key, err)
			}
		}
	}
	if _, err := ex.Exec(ctx, organizationPersonFieldsDDL, nil); err != nil {
		return fmt.Errorf("make person fields unique within their organization: %w", err)
	}
	return nil
}

func readDuplicateFields(ctx context.Context, ex runtime.Executor) ([]storedField, error) {
	rows, err := ex.Query(ctx, organizationPersonFieldsDuplicates, nil)
	if err != nil {
		return nil, fmt.Errorf("find the fields two projects of one organization both defined: %w", err)
	}
	defer rows.Close()
	var out []storedField
	for rows.Next() {
		raw := rows.RawValues()
		field := storedField{id: string(raw[0]), organization: string(raw[1]), key: string(raw[2]), kind: string(raw[3])}
		if err := json.Unmarshal(raw[4], &field.options); err != nil {
			return nil, fmt.Errorf("decode the options of %q: %w", field.key, err)
		}
		if err := json.Unmarshal(raw[5], &field.visibility); err != nil {
			return nil, fmt.Errorf("decode who may read %q: %w", field.key, err)
		}
		out = append(out, field)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find the fields two projects of one organization both defined: %w", err)
	}
	return out, nil
}

// groupByOrganizationKey splits rows read in (organization, key) order into
// the runs that share both.
func groupByOrganizationKey(fields []storedField) [][]storedField {
	var out [][]storedField
	for start := 0; start < len(fields); {
		end := start + 1
		for end < len(fields) && fields[end].organization == fields[start].organization && fields[end].key == fields[start].key {
			end++
		}
		out = append(out, fields[start:end])
		start = end
	}
	return out
}

// mergeFields keeps the oldest of fields one key names in one organization,
// and the ids of the rest, to drop.
//
// Nothing a person has may stop being valid, and nobody may come to read a
// value they could not: the kept field's label, kind and place stay; a choice
// offers every option any copy of the same kind offered, the kept one's
// first; and it is read by those every copy let read it.
func mergeFields(fields []storedField) (storedField, []string) {
	keep := fields[0]
	keep.options = slices.Clone(keep.options)
	visibilities := []storedVisibility{keep.visibility}
	var drop []string
	for _, other := range fields[1:] {
		drop = append(drop, other.id)
		visibilities = append(visibilities, other.visibility)
		if other.kind != keep.kind {
			continue
		}
		for _, option := range other.options {
			if !slices.Contains(keep.options, option) {
				keep.options = append(keep.options, option)
			}
		}
	}
	if keep.options == nil {
		keep.options = []string{}
	}
	keep.visibility = narrowestVisibility(visibilities)
	return keep, drop
}

// The ways a field's values may be read, as storedVisibility.Who has them.
const (
	readByEveryone  = "everyone"
	readByDesigners = "designers"
	readByAdmins    = "admins"
	readByRoles     = "roles"
)

// narrowestVisibility is who may read a field merged from copies that let
// these read it: whoever every copy lets. Administrators always may, so when
// the copies agree on nobody else, administrators alone.
func narrowestVisibility(all []storedVisibility) storedVisibility {
	restricted := make(map[string]bool)
	var roles []string
	rolesSeen := false
	showInMatches := true
	for _, v := range all {
		who := v.Who
		if who == "" || who == readByEveryone {
			continue
		}
		restricted[who] = true
		showInMatches = showInMatches && v.ShowInMatches
		if who == readByRoles {
			if !rolesSeen {
				roles, rolesSeen = slices.Clone(v.Roles), true
				continue
			}
			roles = slices.DeleteFunc(roles, func(role string) bool { return !slices.Contains(v.Roles, role) })
		}
	}
	switch {
	case len(restricted) == 0:
		return storedVisibility{}
	case len(restricted) > 1 || restricted[readByAdmins]:
		return storedVisibility{Who: readByAdmins, ShowInMatches: showInMatches}
	case restricted[readByDesigners]:
		return storedVisibility{Who: readByDesigners, ShowInMatches: showInMatches}
	case len(roles) == 0:
		return storedVisibility{Who: readByAdmins, ShowInMatches: showInMatches}
	default:
		return storedVisibility{Who: readByRoles, Roles: roles, ShowInMatches: showInMatches}
	}
}
