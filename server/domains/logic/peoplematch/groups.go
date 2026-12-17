package peoplematch

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// MaxGroupDepth bounds every walk of the group tree. The tree refuses loops
// when a group is moved, so a walk this long means the data is not what it
// should be; the walk stops rather than spin.
const MaxGroupDepth = 50

// validateGroupTest checks a condition on a person's groups.
func validateGroupTest(c entities.MatchCondition) error {
	want := entities.MatchGroup
	if c.Op == entities.MatchHeadOf || c.Op == entities.MatchHeadOfStarters {
		want = entities.MatchGroupRole
	}
	if c.Field != want {
		return fmt.Errorf("%s tests %q, not %q", c.Op, want, c.Field)
	}
	if c.Levels != 0 || c.StarterField != "" || c.Variable != "" || len(c.Values) > 0 || c.To != "" {
		return fmt.Errorf("%s takes a group's name, or for the starter's group a kind, and nothing else", c.Op)
	}
	value := strings.TrimSpace(c.Value)
	if len(value) > maxValueLength || strings.ContainsFunc(value, isControl) {
		return fmt.Errorf("the group %q is not usable", c.Value)
	}
	if value == "" && c.Op != entities.MatchHeadOfStarters {
		return fmt.Errorf("%s needs the name of a group", c.Op)
	}
	return nil
}

// GroupTree is an organization's groups, for walking up and down them.
type GroupTree struct {
	byID     map[uuid.UUID]entities.GroupNode
	children map[uuid.UUID][]uuid.UUID
}

// NewGroupTree indexes groups.
func NewGroupTree(groups []entities.GroupNode) GroupTree {
	tree := GroupTree{byID: make(map[uuid.UUID]entities.GroupNode, len(groups)), children: map[uuid.UUID][]uuid.UUID{}}
	for _, g := range groups {
		tree.byID[g.ID] = g
		if g.ParentID != nil {
			tree.children[*g.ParentID] = append(tree.children[*g.ParentID], g.ID)
		}
	}
	return tree
}

// Named is the group a rule names, by name or id, among the groups the
// project can name.
func (t GroupTree) Named(name string) (entities.GroupNode, bool) {
	name = strings.TrimSpace(name)
	if id, err := uuid.Parse(name); err == nil {
		g, ok := t.byID[id]
		return g, ok && g.Nameable
	}
	for _, g := range t.byID {
		if g.Nameable && g.Name == name {
			return g, true
		}
	}
	return entities.GroupNode{}, false
}

// Group is the group with id.
func (t GroupTree) Group(id uuid.UUID) (entities.GroupNode, bool) {
	g, ok := t.byID[id]
	return g, ok
}

// Inside is id and every group inside it, at any depth.
func (t GroupTree) Inside(id uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{id}
	seen := map[uuid.UUID]bool{id: true}
	for i := 0; i < len(out); i++ {
		for _, child := range t.children[out[i]] {
			if !seen[child] {
				seen[child] = true
				out = append(out, child)
			}
		}
	}
	return out
}

// Up is id and the groups above it, nearest first.
func (t GroupTree) Up(id uuid.UUID) []entities.GroupNode {
	var out []entities.GroupNode
	seen := map[uuid.UUID]bool{}
	for len(out) < MaxGroupDepth {
		g, ok := t.byID[id]
		if !ok || seen[id] {
			break
		}
		seen[id] = true
		out = append(out, g)
		if g.ParentID == nil {
			break
		}
		id = *g.ParentID
	}
	return out
}

// OfKind is the nearest group of kind at or above from, compared ignoring
// case. An empty kind is from itself.
func (t GroupTree) OfKind(from uuid.UUID, kind string) (entities.GroupNode, bool) {
	kind = strings.TrimSpace(kind)
	for _, g := range t.Up(from) {
		if kind == "" || strings.EqualFold(g.Kind, kind) {
			return g, true
		}
	}
	return entities.GroupNode{}, false
}

// MainGroup is the group that answers "the person's group": the one marked
// main, or their only group. why says why there is none.
func MainGroup(memberships []entities.GroupMembership) (group uuid.UUID, why string) {
	for _, m := range memberships {
		if m.Main {
			return m.GroupID, ""
		}
	}
	switch len(memberships) {
	case 0:
		return uuid.Nil, "is in no group"
	case 1:
		return memberships[0].GroupID, ""
	}
	return uuid.Nil, fmt.Sprintf("is in %d groups and none is marked main", len(memberships))
}

// DescribeGroupTest is a group condition in words, for the rule's
// description. group is the group it was read as.
func DescribeGroupTest(c entities.MatchCondition, group string) string {
	switch c.Op {
	case entities.MatchInGroup:
		return "in " + group
	case entities.MatchInOrInside:
		return "in " + group + ", or inside it"
	case entities.MatchHeadOf:
		return "head of " + group
	}
	if kind := strings.TrimSpace(c.Value); kind != "" {
		return fmt.Sprintf("head of the starter's %s (%s)", strings.ToLower(kind), group)
	}
	return fmt.Sprintf("head of the starter's group (%s)", group)
}
