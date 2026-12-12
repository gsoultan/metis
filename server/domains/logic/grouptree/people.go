package grouptree

import (
	"strings"

	"github.com/google/uuid"
)

// MainGroup is the group that answers "the person's department" when a rule
// asks for one group: the one they marked main, or their only group. A person
// in several groups with none marked has no main group, and a rule needing
// one does not guess.
func MainGroup(memberships []Member) (uuid.UUID, bool) {
	for _, m := range memberships {
		if m.Main {
			return m.Group, true
		}
	}
	if len(memberships) == 1 {
		return memberships[0].Group, true
	}
	return uuid.Nil, false
}

// OfKind walks up from a group to the nearest one of a kind, the group
// itself included: the division a team is in. Kinds compare without regard
// to case, because they are labels people type.
func (t *Tree) OfKind(id uuid.UUID, kind string) (uuid.UUID, bool) {
	for _, g := range t.Chain(id) {
		if strings.EqualFold(t.groups[g].Kind, kind) {
			return g, true
		}
	}
	return uuid.Nil, false
}

// Heads returns who heads a group: its own heads, or when it has none, those
// of the nearest group above it that has some. The group they come from is
// returned too, so a page can say "No head, so Joko (Warehouse)". Nobody when
// no group in the chain has a head: absent a head, work for "the head" goes to
// no one rather than to anyone.
func (t *Tree) Heads(id uuid.UUID, members []Member) ([]uuid.UUID, uuid.UUID) {
	heads := headsByGroup(members)
	for _, g := range t.Chain(id) {
		if len(heads[g]) > 0 {
			return heads[g], g
		}
	}
	return nil, uuid.Nil
}

func headsByGroup(members []Member) map[uuid.UUID][]uuid.UUID {
	heads := map[uuid.UUID][]uuid.UUID{}
	for _, m := range members {
		if m.IsHead() {
			heads[m.Group] = append(heads[m.Group], m.Person)
		}
	}
	return heads
}

// People returns everyone in a group or in a group inside it, each once.
func (t *Tree) People(id uuid.UUID, members []Member) map[uuid.UUID]bool {
	within := t.Within(id)
	people := map[uuid.UUID]bool{}
	for _, m := range members {
		if within[m.Group] {
			people[m.Person] = true
		}
	}
	return people
}
