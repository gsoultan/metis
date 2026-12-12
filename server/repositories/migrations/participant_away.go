package migrations

import (
	"context"
	"fmt"

	"github.com/gsoultan/storm/v2/runtime"
)

// participantAwayVersion adds when a person is away, for rules that skip
// people who are away.
const participantAwayVersion = 72

// participantAwayDDL adds nullable columns, so it rewrites no row and nobody
// is away until somebody says so. A replica still on the release before
// neither reads nor writes them.
const participantAwayDDL = `
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "away_from" timestamptz NULL;
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "away_until" timestamptz NULL;
ALTER TABLE "workflow_users" ADD COLUMN IF NOT EXISTS "away_note" varchar(500) NULL;
`

func addParticipantAway(ctx context.Context, ex runtime.Executor) error {
	if _, err := ex.Exec(ctx, participantAwayDDL, nil); err != nil {
		return fmt.Errorf("add workflow_users away columns: %w", err)
	}
	return nil
}
