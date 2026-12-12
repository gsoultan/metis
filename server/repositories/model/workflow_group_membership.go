package model

import "github.com/gsoultan/storm/v2"

// WorkflowGroupMembership puts a participant in a group.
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
}

func (m *WorkflowGroupMembership) Schema(t *storm.Table) {
	t.PrimaryKey(&m.WorkflowUser, &m.WorkflowGroup)
	t.Col(&m.WorkflowUser).OnDelete(storm.Cascade)
	t.Col(&m.WorkflowGroup).OnDelete(storm.Cascade)
	t.Col(&m.Role).Size(16).Default(memberRole)
	t.Col(&m.Main).Default(no)
}

// memberRole is what everybody in a group was before a group had heads.
const memberRole storm.RawSQL = "'member'::character varying"
