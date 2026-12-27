package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// personShareFieldsVersion gives each share the values the receiving
// organization keeps about the person under its own fields.
const personShareFieldsVersion = 83

// personShareFieldsDDL adds a column with a constant default, which
// PostgreSQL does without rewriting the table. A replica on the release
// before neither reads nor writes it.
const personShareFieldsDDL = `
SET LOCAL lock_timeout = '2s';
ALTER TABLE "person_shares" ADD COLUMN IF NOT EXISTS "fields" jsonb DEFAULT '{}'::jsonb NOT NULL;
`

func addPersonShareFields(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, personShareFieldsDDL, nil); err != nil {
		return fmt.Errorf("add person_shares.fields: %w", err)
	}
	return nil
}
