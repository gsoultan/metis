package grouptree

import "github.com/google/uuid"

// Chain returns the group and the groups it sits in, nearest first: a team,
// its department, its division. It stops at the top, at a group already in
// the chain (a loop written before loops were refused), or after MaxDepth.
func (t *Tree) Chain(id uuid.UUID) []uuid.UUID {
	var chain []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for current, ok := t.groups[id]; ok && !seen[current.ID] && len(chain) < MaxDepth; current, ok = t.groups[t.parentOf(current)] {
		seen[current.ID] = true
		chain = append(chain, current.ID)
	}
	return chain
}

// Within returns the group and every group inside it, at any depth below it
// up to MaxDepth: who "is in, or inside" it.
func (t *Tree) Within(id uuid.UUID) map[uuid.UUID]bool {
	within := map[uuid.UUID]bool{}
	if _, ok := t.groups[id]; !ok {
		return within
	}
	level := []uuid.UUID{id}
	for depth := 0; len(level) > 0 && depth < MaxDepth; depth++ {
		level = t.nextLevel(level, within)
	}
	return within
}

// nextLevel marks a level as within and returns the unseen groups below it.
func (t *Tree) nextLevel(level []uuid.UUID, within map[uuid.UUID]bool) []uuid.UUID {
	var below []uuid.UUID
	for _, id := range level {
		if within[id] {
			continue
		}
		within[id] = true
		below = append(below, t.children[id]...)
	}
	return below
}

// Depth is how many groups the chain from the top down to this one holds.
func (t *Tree) Depth(id uuid.UUID) int { return len(t.Chain(id)) }

// height is how many levels the group and those inside it span: 1 for a
// group with nothing inside.
func (t *Tree) height(id uuid.UUID) int {
	h := 0
	seen := map[uuid.UUID]bool{}
	for level := []uuid.UUID{id}; len(level) > 0 && h < MaxDepth+1; h++ {
		level = t.nextLevel(level, seen)
	}
	return h
}
