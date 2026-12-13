package grouptree

import "github.com/google/uuid"

// CheckMove says whether a group may be put inside parent, uuid.Nil being the
// top. It is refused when parent is not one of the organization's groups,
// when parent is the group or sits inside it, and when the group and
// everything inside it would end up more than MaxDepth deep.
func (t *Tree) CheckMove(id, parent uuid.UUID) error {
	if parent == uuid.Nil {
		return nil
	}
	if _, ok := t.groups[parent]; !ok {
		return ErrUnknownGroup
	}
	if t.Within(id)[parent] {
		return ErrLoop
	}
	if t.Depth(parent)+t.height(id) > MaxDepth {
		return ErrTooDeep
	}
	return nil
}
