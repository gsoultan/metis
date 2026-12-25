package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// WorkflowGroupMembership puts a participant in a group: it is one of their
// positions. A person may hold several, each in its own unit with its own
// title and its own manager.
//
// The pair is the primary key, so somebody cannot be added to a group twice and
// removing them once is enough.
type WorkflowGroupMembership struct {
	WorkflowUser  WorkflowUser
	WorkflowGroup WorkflowGroup

	// Role is what the person is in the group: a member, or its head. A
	// group may have more than one head, or none, in which case work for "the
	// head" goes to the head of the group it sits in.
	Role string

	// Main marks the one group that answers "the person's department" when
	// they are in several. At most one per person is main; a person in one
	// group is answered by it whether or not it is marked.
	Main bool

	// Title is what the person is called in this position: Payables Lead,
	// Acting Head of Tax. Empty when nobody has said.
	Title *string

	// ReportsTo is who the person reports to in this position: their
	// manager. A person whose manager goes reports to nobody, rather than
	// losing the position.
	ReportsTo *WorkflowUser

	// ValidFrom and ValidUntil bound an acting or temporary position. A
	// position outside them is kept for the record but reads as not held:
	// work offered to its unit does not reach the person through it.
	ValidFrom  *time.Time
	ValidUntil *time.Time

	// FromDirectory marks the position a directory sync placed the person
	// in. The next sync moves or ends it; a position made by hand it leaves
	// alone.
	FromDirectory bool
}

func (m *WorkflowGroupMembership) Schema(t *storm.Table) {
	t.PrimaryKey(&m.WorkflowUser, &m.WorkflowGroup)
	t.Col(&m.WorkflowUser).OnDelete(storm.Cascade)
	t.Col(&m.WorkflowGroup).OnDelete(storm.Cascade)
	t.Col(&m.Role).Size(16).Default(memberRole)
	t.Col(&m.Main).Default(no)
	t.Col(&m.Title).Size(maxPositionTitle)
	t.Col(&m.ReportsTo).OnDelete(storm.SetNull).Index()
	t.Col(&m.FromDirectory).Default(no)
}

// maxPositionTitle is the longest title a position holds.
const maxPositionTitle = 120

// memberRole is what everybody in a group was before a group had heads.
const memberRole storm.RawSQL = "'member'::character varying"
