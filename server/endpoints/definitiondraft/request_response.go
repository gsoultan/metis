package definitiondraft

import (
	"encoding/json"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// ListDraftsRequest names a project.
type ListDraftsRequest struct {
	ProjectID string `json:"-"`
}

// ListDraftsResponse is the project's drafts, most recently saved first,
// without their canvases.
type ListDraftsResponse struct {
	Drafts []DraftView `json:"drafts"`
	Err    error       `json:"err,omitzero"`
}

func (r ListDraftsResponse) Failed() error { return r.Err }

// GetDraftRequest names one process of a project.
type GetDraftRequest struct {
	ProjectID  string `json:"-"`
	ProcessKey string `json:"-"`
}

// DraftResponse is one draft, canvas and all.
type DraftResponse struct {
	Draft *DraftView `json:"draft,omitzero"`
	Err   error      `json:"err,omitzero"`
}

func (r DraftResponse) Failed() error { return r.Err }

// SaveDraftRequest saves a process's draft.
//
// The project and process are taken from the address, never the body, so a
// draft cannot be moved to another process by saving it. Revision is the one
// the canvas was opened at: 0 to start a draft, and a draft somebody has
// saved since is refused rather than overwritten.
type SaveDraftRequest struct {
	ProjectID  string `json:"-"`
	ProcessKey string `json:"-"`

	Name     string          `json:"name"`
	Revision int64           `json:"revision"`
	Content  json.RawMessage `json:"content"`
}

// DeleteDraftRequest discards a process's draft: only the given revision of
// it, when there is one.
type DeleteDraftRequest struct {
	ProjectID  string `json:"-"`
	ProcessKey string `json:"-"`
	Revision   int64  `json:"-"`
}

// DeleteDraftResponse is empty on success.
type DeleteDraftResponse struct {
	Err error `json:"err,omitzero"`
}

func (r DeleteDraftResponse) Failed() error { return r.Err }

// DraftView is a draft as the API shows it. Content is left out of a list.
type DraftView struct {
	ID         string          `json:"id"`
	ProjectID  string          `json:"project_id"`
	ProcessKey string          `json:"process_key"`
	Name       string          `json:"name"`
	Revision   int64           `json:"revision"`
	SavedBy    string          `json:"saved_by"`
	Content    json.RawMessage `json:"content,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// ViewOf maps a draft to its view.
func ViewOf(d entities.DefinitionDraft) DraftView {
	view := DraftView{
		ID:         d.ID.String(),
		ProcessKey: d.ProcessKey,
		Name:       d.Name,
		Revision:   d.Revision,
		SavedBy:    d.SavedBy,
		Content:    d.Content,
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
	}
	if d.Project != nil {
		view.ProjectID = d.Project.ID.String()
	}
	return view
}
