package model

import "github.com/gsoultan/storm/v2"

// DefinitionDraft is a process being designed and not yet deployed in this
// shape: the designer's working copy, kept on the server.
//
// Kept by process key rather than by definition row, as simulation cases are:
// a draft of a new process has no row yet, and a draft of a deployed one is
// the next version, which has none either.
type DefinitionDraft struct {
	storm.Model

	Project    Project
	ProcessKey string
	Name       string

	// Revision counts saves, from 1. A save names the revision it was made
	// from, and the update is conditional on it.
	Revision int64

	// SavedBy is who saved it last, as a label: it outlives the account.
	SavedBy string

	// Content is the canvas, read and written whole and never queried into.
	Content storm.JSON
}

func (d *DefinitionDraft) Schema(t *storm.Table) {
	t.Name("definition_drafts")
	t.Col(&d.ProcessKey).Size(255)
	t.Col(&d.Name).Size(255)
	t.Col(&d.SavedBy).Size(255)
	// A draft is work on a project, with no meaning outside it.
	t.Col(&d.Project).OnDelete(storm.Cascade)
	// One draft per process. Also the list's index: a project's drafts.
	t.Unique(&d.Project, &d.ProcessKey)
}

// Projections declares the list's read: a draft without its canvas. The
// canvas is the whole of the row's weight, and the process list shows none
// of it; it is read one draft at a time, when the designer opens one.
func (d *DefinitionDraft) Projections(p *storm.Projections) {
	p.Named("Summary",
		&d.ID, &d.CreatedAt, &d.UpdatedAt, &d.Project, &d.ProcessKey, &d.Name, &d.Revision, &d.SavedBy)
}
