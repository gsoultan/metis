package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// WorkflowGroup is a named set of participants, so a process can offer a task
// to a team without naming each member in the model.
//
// It is not a role. A group is who a task can be offered to — BPMN's
// candidateGroups — and belonging to one grants nothing except the chance to
// claim work addressed to it. Permissions are PlatformRole's job, on the other
// population entirely.
//
// The old Group table conflated the two: it was the candidate list a task could
// be offered to *and* it carried the platform roles its members inherited.
// Answering both from one row is why granting somebody an inbox also granted
// them the platform.
type WorkflowGroup struct {
	storm.Model

	// Project is the project the group was made in. A group made at the
	// organization level has none: it belongs to every project of the
	// organization alike.
	Project *Project

	// Organization is the organization the group belongs to. A group is the
	// organization's, shared by its projects; Project is the project it was
	// made in, until the groups of an organization are merged.
	//
	// Nullable until reads move to the organization: until then groups are
	// still made by project, and the step that moves them fills what was made
	// in between and makes it required.
	Organization *Organization

	// Parent is the group this one sits in: a team in a department, a
	// department in a division. A group with no parent is at the top.
	Parent *WorkflowGroup

	// Kind is a label, not a behaviour: Division, Department, Team, or one
	// an administrator adds. Every kind nests and has heads the same way.
	Kind *string

	// Name is what a process model refers to in its candidate groups. Unique
	// within the project, for the same reason a participant's username is.
	Name        string
	Description *string

	Members []WorkflowGroupMembership

	DeletedAt *time.Time
}

func (g *WorkflowGroup) Schema(t *storm.Table) {
	t.Col(&g.Name).Size(255)
	t.Col(&g.Organization).OnDelete(storm.Cascade).Index()
	// A group whose parent goes keeps its own members and moves to the top,
	// rather than disappearing with it.
	t.Col(&g.Parent).OnDelete(storm.SetNull).Index()
	t.Col(&g.Kind).Size(40)
	// Across the deleted rows: memberships name the group by id, so a second
	// group of the same name would split one group's membership in two.
	t.UniqueAcrossDeleted(&g.Project, &g.Name)
	t.Col(&g.DeletedAt).Index()
	// Declared, so the predicate is compiled into every read of this table
	// rather than written out at each call site. See the note in doc.go.
	t.SoftDelete(&g.DeletedAt)
}
