package entities

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// MaxDefinitionDraftBytes bounds the canvas one draft keeps, as it is stored.
//
// A draft is the designer's whole working copy, positions and all, and the
// largest real models are a few hundred kilobytes. The bound is what a request
// may carry at all (2 MiB, the HTTP server's cap, which a deploy is held to as
// well) less room for the draft's name and revision, so anything the designer
// could deploy it can also save.
const MaxDefinitionDraftBytes = 2<<20 - 4<<10

// MaxDefinitionDraftsPerProject bounds the drafts one project keeps.
//
// The process list reads every draft of a project on each visit, beside the
// deployed processes, so a list somebody could grow without end would be a
// read that grows without end. Two hundred processes being designed at once is
// well past any team; past it, a draft has to be deployed or thrown away first.
const MaxDefinitionDraftsPerProject = 200

// MaxDefinitionDraftNameLength is the name column's size, in characters.
const MaxDefinitionDraftNameLength = 255

// DefinitionDraft is a process being designed: the designer's working copy,
// saved on the server so it outlives the browser tab it was drawn in and shows
// in the process list before anybody deploys it.
//
// One per process key in a project. A draft is never run, never simulated as
// it is stored and never released: Content is kept as the designer sent it
// and read back whole, so the engine does not interpret it at all. Deploying
// is still the only way a process reaches the engine, and every check a
// deploy makes is made then.
//
// Revision counts saves. A save names the revision it was made from and is
// refused when the draft has moved on since, so two people editing the same
// process cannot overwrite each other without being told.
//
// No JSON or ORM tags: an endpoint maps it to a view, and a repository maps it
// to a row.
type DefinitionDraft struct {
	ID         uuid.UUID
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Project    *Project
	ProcessKey string
	Name       string
	Revision   int64
	// SavedBy is who saved it last, as the people list names them. A label
	// for the list rather than a reference, so it survives the account.
	SavedBy string
	// Content is the canvas, as the designer sent it. Empty on a list read,
	// which does not need it.
	Content json.RawMessage
}
