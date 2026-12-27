package model

import "github.com/gsoultan/storm/v2"

// FormerName is a name a person or a group of an organization used to have.
//
// A process names people and groups by name: its assignee, its candidate
// users and groups, the groups its rules test. Renaming somebody would
// otherwise leave every process written against the old name offering work
// to nobody, and a process is a business commitment its author may not be
// around to edit. A former name keeps answering for whoever had it, until an
// administrator lets it go.
//
// Exactly one of WorkflowUser and WorkflowGroup is set, as Kind says.
type FormerName struct {
	storm.Model

	Organization Organization

	// Kind is "person" or "group".
	Kind string
	Name string

	WorkflowUser  *WorkflowUser
	WorkflowGroup *WorkflowGroup
}

func (f *FormerName) Schema(t *storm.Table) {
	t.Name("former_names")
	t.Col(&f.Organization).OnDelete(storm.Cascade)
	t.Col(&f.Kind).Size(10)
	t.Col(&f.Name).Size(255)
	t.Col(&f.WorkflowUser).OnDelete(storm.Cascade).Index()
	t.Col(&f.WorkflowGroup).OnDelete(storm.Cascade).Index()
	// One owner per name: a name that answered for two would split who gets
	// the work.
	t.Index(&f.Organization, &f.Kind, &f.Name).Unique().Named("ux_former_names_name")
}
