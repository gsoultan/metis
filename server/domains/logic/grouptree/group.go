package grouptree

import "github.com/google/uuid"

// Group is one group as the tree sees it: where it sits and what it is.
type Group struct {
	ID     uuid.UUID
	Parent uuid.UUID // uuid.Nil at the top
	Name   string
	Kind   string
}
