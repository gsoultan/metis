package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// DirectoryPlacementRepository writes where a directory says a project's
// people sit, and when a directory last wrote them.
type DirectoryPlacementRepository interface {
	// Place puts each person named in the unit, title, manager and roles
	// their place says, each person in a transaction of their own. A unit,
	// manager or role the organization does not have is said in that
	// person's notes and leaves what it would have changed as it was.
	// Somebody the project cannot reach is skipped.
	Place(ctx context.Context, projectID uuid.UUID, places []entities.DirectoryPlace) ([]entities.PlaceOutcome, error)
	// MarkSynced records that source wrote the people named at at.
	MarkSynced(ctx context.Context, projectID, sourceID uuid.UUID, usernames []string, at time.Time) error
}
