package grouptree

import "errors"

// What a change to the tree can be refused for.
var (
	// ErrLoop is a group put inside itself, or inside a group inside it.
	ErrLoop = errors.New("a group cannot sit inside itself or inside a group within it")
	// ErrTooDeep is a tree more than MaxDepth groups from top to bottom.
	ErrTooDeep = errors.New("groups can be nested at most 12 deep")
	// ErrUnknownGroup is a parent that is not one of the organization's groups.
	ErrUnknownGroup = errors.New("that group is not in this organization")
)
