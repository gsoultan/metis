package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personFieldVisibilityVersion adds who may read people's values for each
// person field.
const personFieldVisibilityVersion = 71

// personFieldVisibilityDDL adds the column with a default, so it rewrites no
// row, and every field defined before it stays visible to everyone, as it
// was. A replica still on the release before neither reads nor writes it.
const personFieldVisibilityDDL = `
ALTER TABLE "person_fields" ADD COLUMN IF NOT EXISTS "visibility" jsonb DEFAULT '{}'::jsonb NOT NULL;
`

func addPersonFieldVisibility(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personFieldVisibilityDDL, nil); err != nil {
		return fmt.Errorf("add person_fields.visibility: %w", err)
	}
	return nil
}
