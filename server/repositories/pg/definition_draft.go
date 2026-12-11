package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/definitiondraft"
)

type definitionDraftRepository struct{ conn }

// NewDefinitionDraftRepository returns the store of the processes being
// designed.
func NewDefinitionDraftRepository(c *db.Conn) contracts.DefinitionDraftRepository {
	return &definitionDraftRepository{conn{conn: c}}
}

// errTooManyDrafts refuses a new draft past the bound a project keeps.
var errTooManyDrafts = apierr.Invalidf(
	"this project already has %d processes saved as drafts; deploy or discard one before starting another",
	entities.MaxDefinitionDraftsPerProject)

// List lists a project's drafts, most recently saved first, without their
// canvases.
//
// Read up to one past the bound, as simulation cases are, so a project that
// somehow holds more is shown all it can rather than a list that looks whole.
func (r *definitionDraftRepository) List(ctx context.Context, projectID uuid.UUID) ([]entities.DefinitionDraft, error) {
	if err := r.requireDraftProject(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := definitiondraft.New().
		Where(definitiondraft.ProjectID.Eq(projectID)).
		Order(definitiondraft.UpdatedAt.Desc(), definitiondraft.ID.Desc()).
		Limit(entities.MaxDefinitionDraftsPerProject+1).
		AllSummary(ctx, ex)
	if err != nil {
		return nil, fmt.Errorf("could not list the project's drafts: %w", err)
	}
	drafts := make([]entities.DefinitionDraft, 0, len(rows))
	for _, row := range rows {
		drafts = append(drafts, entities.DefinitionDraft{
			ID:         row.ID,
			CreatedAt:  row.CreatedAt,
			UpdatedAt:  row.UpdatedAt,
			Project:    &entities.Project{ID: row.ProjectID},
			ProcessKey: row.ProcessKey,
			Name:       row.Name,
			Revision:   row.Revision,
			SavedBy:    row.SavedBy,
		})
	}
	return drafts, nil
}

// Get reads one draft, canvas and all.
func (r *definitionDraftRepository) Get(ctx context.Context, projectID uuid.UUID, processKey string) (entities.DefinitionDraft, error) {
	row, found, err := r.row(ctx, projectID, processKey, false)
	if err != nil {
		return entities.DefinitionDraft{}, err
	}
	if !found {
		return entities.DefinitionDraft{}, fmt.Errorf("%w: this process has no saved draft", apierr.ErrNotFound)
	}
	return draftFrom(row), nil
}

// Save stores a draft made from fromRevision.
//
// The row is read FOR UPDATE and written in the caller's transaction, so two
// saves of the same draft are taken one after the other and the second finds
// the revision the first wrote. Two saves of a draft that does not exist yet
// have no row to lock; the unique key on (project, process) refuses the
// second insert instead, and it is answered the same way.
func (r *definitionDraftRepository) Save(ctx context.Context, d entities.DefinitionDraft, fromRevision int64) (entities.DefinitionDraft, error) {
	if d.Project == nil || d.ProcessKey == "" {
		return entities.DefinitionDraft{}, errors.New("a draft names a project and a process")
	}
	row, found, err := r.row(ctx, d.Project.ID, d.ProcessKey, true)
	if err != nil {
		return entities.DefinitionDraft{}, err
	}
	switch {
	case !found && fromRevision != 0:
		return entities.DefinitionDraft{}, apierr.Conflictf(
			"this draft was deployed or discarded while you were editing; save again to keep your changes as a new draft")
	case !found:
		return r.insert(ctx, d)
	case row.Revision != fromRevision:
		return entities.DefinitionDraft{}, conflictWith(row)
	}
	return r.update(ctx, row, d)
}

// Delete removes a draft, or only the given revision of it.
func (r *definitionDraftRepository) Delete(ctx context.Context, projectID uuid.UUID, processKey string, revision int64) error {
	row, found, err := r.row(ctx, projectID, processKey, true)
	if err != nil || !found {
		return err
	}
	if revision != 0 && row.Revision != revision {
		return conflictWith(row)
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return err
	}
	if err := definitiondraft.Delete(ctx, ex, row.ID); err != nil {
		return fmt.Errorf("could not discard the draft: %w", err)
	}
	return nil
}

func (r *definitionDraftRepository) insert(ctx context.Context, d entities.DefinitionDraft) (entities.DefinitionDraft, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return entities.DefinitionDraft{}, err
	}
	held, err := definitiondraft.New().Where(definitiondraft.ProjectID.Eq(d.Project.ID)).Count(ctx, ex)
	if err != nil {
		return entities.DefinitionDraft{}, fmt.Errorf("could not count the project's drafts: %w", err)
	}
	if held >= entities.MaxDefinitionDraftsPerProject {
		return entities.DefinitionDraft{}, errTooManyDrafts
	}
	ins := definitiondraft.Create()
	ins.SetID(uuid.Must(uuid.NewV7()))
	ins.SetProjectID(d.Project.ID)
	ins.SetProcessKey(d.ProcessKey)
	ins.SetName(d.Name)
	ins.SetRevision(1)
	ins.SetSavedBy(d.SavedBy)
	ins.SetContent(runtime.JSON(d.Content))
	row, err := ins.Insert(ctx, ex)
	if errors.Is(err, runtime.ErrConflict) {
		return entities.DefinitionDraft{}, apierr.Conflictf(
			"somebody else started a draft of this process a moment ago; open it from the process list to carry on")
	}
	if err != nil {
		return entities.DefinitionDraft{}, fmt.Errorf("could not save the draft: %w", err)
	}
	return draftFrom(row), nil
}

func (r *definitionDraftRepository) update(ctx context.Context, row definitiondraft.Row, d entities.DefinitionDraft) (entities.DefinitionDraft, error) {
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return entities.DefinitionDraft{}, err
	}
	mut := definitiondraft.Mutate(row)
	mut.SetName(d.Name)
	mut.SetSavedBy(d.SavedBy)
	mut.SetContent(runtime.JSON(d.Content))
	mut.SetRevision(row.Revision + 1)
	mut.SetUpdatedAtNow()
	if err := mut.Update(ctx, ex); err != nil {
		return entities.DefinitionDraft{}, fmt.Errorf("could not save the draft: %w", err)
	}
	updated, found, err := r.row(ctx, d.Project.ID, d.ProcessKey, false)
	if err != nil {
		return entities.DefinitionDraft{}, err
	}
	if !found {
		return entities.DefinitionDraft{}, errors.New("the draft was saved and then could not be read back")
	}
	return draftFrom(updated), nil
}

// row reads one draft of the caller's, locking it when asked. A draft in a
// project that is not theirs is answered as no draft at all.
func (r *definitionDraftRepository) row(ctx context.Context, projectID uuid.UUID, processKey string, lock bool) (definitiondraft.Row, bool, error) {
	if err := r.requireDraftProject(ctx, projectID); err != nil {
		return definitiondraft.Row{}, false, err
	}
	ex, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return definitiondraft.Row{}, false, err
	}
	q := definitiondraft.New().Where(definitiondraft.ProjectID.Eq(projectID), definitiondraft.ProcessKey.Eq(processKey))
	if lock {
		q = q.ForUpdate()
	}
	row, found, err := q.One(ctx, ex)
	if err != nil {
		return definitiondraft.Row{}, false, fmt.Errorf("could not read the draft: %w", err)
	}
	return row, found, nil
}

// requireDraftProject refuses a project that is not the caller's, and one
// that is not named at all: requireProjectInTenant lets the nil project
// through, for reads that span every project, and a draft is always in one.
func (r *definitionDraftRepository) requireDraftProject(ctx context.Context, projectID uuid.UUID) error {
	if projectID == uuid.Nil {
		return apierr.Invalidf("a draft is kept in a project; name the project")
	}
	return r.requireProjectInTenant(ctx, projectID)
}

// conflictWith says who saved the draft since, so the person refused knows
// whose work they would be overwriting.
func conflictWith(row definitiondraft.Row) error {
	by := row.SavedBy
	if by == "" {
		by = "somebody else"
	}
	return apierr.Conflictf("%s saved this draft at %s, after you opened it; reload to see their changes before saving yours",
		by, row.UpdatedAt.UTC().Format("15:04 UTC on 2 Jan"))
}

func draftFrom(row definitiondraft.Row) entities.DefinitionDraft {
	return entities.DefinitionDraft{
		ID:         row.ID,
		CreatedAt:  row.CreatedAt,
		UpdatedAt:  row.UpdatedAt,
		Project:    &entities.Project{ID: row.ProjectID},
		ProcessKey: row.ProcessKey,
		Name:       row.Name,
		Revision:   row.Revision,
		SavedBy:    row.SavedBy,
		Content:    []byte(row.Content),
	}
}
