package grouptree

import (
	"cmp"
	"slices"

	"github.com/google/uuid"
)

// MaxDepth is how many groups a chain may hold from the top down. An
// organization, division, department, team and squad is five; twelve leaves
// room for any real organization while bounding every walk up and down.
const MaxDepth = 12

// Tree is an organization's groups, indexed for walking.
type Tree struct {
	groups   map[uuid.UUID]Group
	children map[uuid.UUID][]uuid.UUID
}

// New indexes groups. A group whose parent is not among them is treated as
// being at the top, so a dangling row cannot hide a group from the chart.
func New(groups []Group) *Tree {
	t := &Tree{groups: make(map[uuid.UUID]Group, len(groups)), children: map[uuid.UUID][]uuid.UUID{}}
	for _, g := range groups {
		t.groups[g.ID] = g
	}
	for _, g := range groups {
		t.children[t.parentOf(g)] = append(t.children[t.parentOf(g)], g.ID)
	}
	for parent := range t.children {
		slices.SortFunc(t.children[parent], t.byName)
	}
	return t
}

// Group returns the group with that id.
func (t *Tree) Group(id uuid.UUID) (Group, bool) {
	g, ok := t.groups[id]
	return g, ok
}

// Roots returns the groups at the top, by name.
func (t *Tree) Roots() []uuid.UUID { return t.children[uuid.Nil] }

// Children returns the groups directly inside one, by name.
func (t *Tree) Children(id uuid.UUID) []uuid.UUID { return t.children[id] }

// parentOf is the group's parent, or uuid.Nil when it has none the tree
// knows.
func (t *Tree) parentOf(g Group) uuid.UUID {
	if _, ok := t.groups[g.Parent]; !ok || g.Parent == g.ID {
		return uuid.Nil
	}
	return g.Parent
}

func (t *Tree) byName(a, b uuid.UUID) int {
	return cmp.Or(cmp.Compare(t.groups[a].Name, t.groups[b].Name), cmp.Compare(a.String(), b.String()))
}
