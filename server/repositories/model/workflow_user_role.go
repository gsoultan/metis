package model

import "github.com/gsoultan/storm/v2"

// WorkflowUserRole gives a person a role. A person may hold any number.
//
// The pair is the primary key, so a role is held once and taking it away
// once is enough.
type WorkflowUserRole struct {
	WorkflowUser WorkflowUser
	WorkflowRole WorkflowRole

	// FromDirectory marks a role a directory sync gave. The next sync takes
	// it away when the directory stops naming it; a role given by hand it
	// leaves alone.
	FromDirectory bool
}

func (r *WorkflowUserRole) Schema(t *storm.Table) {
	t.PrimaryKey(&r.WorkflowUser, &r.WorkflowRole)
	t.Col(&r.WorkflowUser).OnDelete(storm.Cascade)
	t.Col(&r.WorkflowRole).OnDelete(storm.Cascade).Index()
	t.Col(&r.FromDirectory).Default(no)
}
