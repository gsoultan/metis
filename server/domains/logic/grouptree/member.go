package grouptree

import "github.com/google/uuid"

// Roles a person can have in a group.
const (
	RoleMember = "member"
	RoleHead   = "head"
)

// Member is one person's place in one group.
type Member struct {
	Person uuid.UUID
	Group  uuid.UUID
	Role   string
	Main   bool
}

// IsHead reports whether the person heads the group.
func (m Member) IsHead() bool { return m.Role == RoleHead }
