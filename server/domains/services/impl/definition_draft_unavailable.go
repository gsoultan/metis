package impl

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
)

// errNoDefinitionDrafts is what every method of a facade built without the
// draft service answers, for the reason errNoRetentionHolds gives.
var errNoDefinitionDrafts = errors.New("saved drafts are unavailable: this server was wired without them")

// unavailableDefinitionDrafts is the Null Object for a facade built without
// the draft service.
type unavailableDefinitionDrafts struct{}

// NewUnavailableDefinitionDraftService returns a service that refuses every
// call, for a facade built without the real one.
func NewUnavailableDefinitionDraftService() contracts.DefinitionDraftService {
	return unavailableDefinitionDrafts{}
}

func (unavailableDefinitionDrafts) ListDefinitionDrafts(context.Context, uuid.UUID) ([]entities.DefinitionDraft, error) {
	return nil, errNoDefinitionDrafts
}

func (unavailableDefinitionDrafts) GetDefinitionDraft(context.Context, uuid.UUID, string) (entities.DefinitionDraft, error) {
	return entities.DefinitionDraft{}, errNoDefinitionDrafts
}

func (unavailableDefinitionDrafts) SaveDefinitionDraft(context.Context, entities.DefinitionDraft, int64) (entities.DefinitionDraft, error) {
	return entities.DefinitionDraft{}, errNoDefinitionDrafts
}

func (unavailableDefinitionDrafts) DeleteDefinitionDraft(context.Context, uuid.UUID, string, int64) error {
	return errNoDefinitionDrafts
}
