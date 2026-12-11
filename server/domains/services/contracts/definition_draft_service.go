package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// DefinitionDraftService keeps the processes being designed: the designer's
// working copy of each, saved on the server before it is deployed. Gated as
// designing is, to whoever may design processes.
type DefinitionDraftService interface {
	// ListDefinitionDrafts lists a project's drafts without their canvases,
	// most recently saved first.
	ListDefinitionDrafts(ctx context.Context, projectID uuid.UUID) ([]entities.DefinitionDraft, error)
	// GetDefinitionDraft reads one process's draft, canvas and all.
	GetDefinitionDraft(ctx context.Context, projectID uuid.UUID, processKey string) (entities.DefinitionDraft, error)
	// SaveDefinitionDraft stores a draft made from fromRevision: 0 starts one,
	// and any other is refused as a conflict once somebody has saved since.
	SaveDefinitionDraft(ctx context.Context, draft entities.DefinitionDraft, fromRevision int64) (entities.DefinitionDraft, error)
	// DeleteDefinitionDraft discards a process's draft; with a revision, only
	// that revision of it.
	DeleteDefinitionDraft(ctx context.Context, projectID uuid.UUID, processKey string, revision int64) error
}
