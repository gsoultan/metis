package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// DefinitionDraftRepository keeps the processes being designed, one draft per
// process key. Every method is scoped to the caller's organization: a draft
// of somebody else's project is answered as one that is not there.
type DefinitionDraftRepository interface {
	// List lists a project's drafts without their canvases, most recently
	// saved first.
	List(ctx context.Context, projectID uuid.UUID) ([]entities.DefinitionDraft, error)
	// Get reads one draft, canvas and all. A process with no draft is not
	// found.
	Get(ctx context.Context, projectID uuid.UUID, processKey string) (entities.DefinitionDraft, error)
	// Save stores a draft made from fromRevision: a new one when that is 0,
	// otherwise the draft at that revision, moved on by one. A draft that has
	// moved on since, or one that was started meanwhile, is a conflict. It
	// reads and writes the same row, so it runs in the caller's transaction.
	Save(ctx context.Context, draft entities.DefinitionDraft, fromRevision int64) (entities.DefinitionDraft, error)
	// Delete removes a draft. With a revision, only that revision: a draft
	// somebody has saved since is a conflict and is kept. A draft that is not
	// there is not an error, since what was asked for is already so.
	Delete(ctx context.Context, projectID uuid.UUID, processKey string, revision int64) error
}
