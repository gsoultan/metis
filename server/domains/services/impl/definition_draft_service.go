package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/repositories"
)

type definitionDraftService struct {
	repo repositories.Repository
}

// NewDefinitionDraftService returns the service that keeps the processes
// being designed.
func NewDefinitionDraftService(repo repositories.Repository) contracts.DefinitionDraftService {
	return &definitionDraftService{repo: repo}
}

func (s *definitionDraftService) ListDefinitionDrafts(ctx context.Context, projectID uuid.UUID) ([]entities.DefinitionDraft, error) {
	return s.repo.DefinitionDraft().List(ctx, projectID)
}

func (s *definitionDraftService) GetDefinitionDraft(ctx context.Context, projectID uuid.UUID, processKey string) (entities.DefinitionDraft, error) {
	key, err := periodProcessKey(processKey)
	if err != nil {
		return entities.DefinitionDraft{}, err
	}
	return s.repo.DefinitionDraft().Get(ctx, projectID, key)
}

// SaveDefinitionDraft checks a draft and stores it, in one transaction: the
// repository reads the row it then writes, and the revision it compares is
// only meaningful while that row is locked.
func (s *definitionDraftService) SaveDefinitionDraft(ctx context.Context, d entities.DefinitionDraft, fromRevision int64) (entities.DefinitionDraft, error) {
	if err := checkDefinitionDraft(&d, fromRevision); err != nil {
		return entities.DefinitionDraft{}, err
	}
	d.SavedBy = draftAuthor(ctx)
	var saved entities.DefinitionDraft
	err := s.repo.UnitOfWork().Do(ctx, func(ctx context.Context) error {
		var err error
		saved, err = s.repo.DefinitionDraft().Save(ctx, d, fromRevision)
		return err
	})
	return saved, err
}

func (s *definitionDraftService) DeleteDefinitionDraft(ctx context.Context, projectID uuid.UUID, processKey string, revision int64) error {
	key, err := periodProcessKey(processKey)
	if err != nil {
		return err
	}
	if revision < 0 {
		return apierr.Invalidf("a draft's revision counts up from 1; %d is not one", revision)
	}
	return s.repo.UnitOfWork().Do(ctx, func(ctx context.Context) error {
		return s.repo.DefinitionDraft().Delete(ctx, projectID, key, revision)
	})
}

// checkDefinitionDraft refuses a draft that could not be kept, and trims what
// it keeps.
//
// The canvas is untrusted input like any definition, but a draft is never
// run: it is stored and handed back to the designer whole. So what is checked
// is only what storing it needs — that it is one JSON object and not too
// large. Whether it would run is the deploy's question, asked when somebody
// deploys it, with the checks every deploy makes.
func checkDefinitionDraft(d *entities.DefinitionDraft, fromRevision int64) error {
	key, err := periodProcessKey(d.ProcessKey)
	if err != nil {
		return err
	}
	d.ProcessKey = key

	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		d.Name = key
	}
	if utf8.RuneCountInString(d.Name) > entities.MaxDefinitionDraftNameLength {
		return apierr.Invalidf("give the process a name of at most %d characters", entities.MaxDefinitionDraftNameLength)
	}
	if fromRevision < 0 {
		return apierr.Invalidf("a draft's revision counts up from 1; %d is not one", fromRevision)
	}
	if len(d.Content) > entities.MaxDefinitionDraftBytes {
		return apierr.Invalidf("this process is %d KiB as a draft; a draft keeps at most %d KiB",
			len(d.Content)>>10, entities.MaxDefinitionDraftBytes>>10)
	}
	trimmed := bytes.TrimSpace(d.Content)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return apierr.Invalidf("a draft's content is the canvas as one JSON object")
	}
	d.Content = trimmed
	return nil
}

// draftAuthor is who is saving, as the people list names them, so a conflict
// can say whose work would be overwritten. Nobody signed in is system work,
// which has no name to give.
func draftAuthor(ctx context.Context) string {
	caller := signedIn(ctx)
	if caller == nil {
		return ""
	}
	for _, name := range []string{caller.DisplayName, caller.FullName, caller.Username} {
		if name = strings.TrimSpace(name); name != "" {
			if utf8.RuneCountInString(name) > entities.MaxDefinitionDraftNameLength {
				name = string([]rune(name)[:entities.MaxDefinitionDraftNameLength])
			}
			return name
		}
	}
	return ""
}
