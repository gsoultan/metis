package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// PlatformAssignment lets a member of the platform team into one organization,
// with one role, for a while.
//
// The platform team belongs to no organization. To see or change one
// organization's data a member assigns themselves to it, saying why and for
// how long, and the organization's administrators are told. The row is the
// record of it and is never deleted while the account lives: ending an
// assignment early, or reaching its end, leaves it in place for the
// organization to read.
type PlatformAssignment struct {
	storm.Model

	User         User
	Organization Organization
	// Role is the one role the account acts with in the organization.
	Role   string
	Reason string
	// ExpiresAt is when the assignment ends of itself.
	ExpiresAt time.Time
	// EndedAt is when it was ended before that, by its holder or by leaving
	// the team.
	EndedAt *time.Time
}

func (a *PlatformAssignment) Schema(t *storm.Table) {
	t.Name("platform_assignments")
	// Deleting the account or the organization takes its assignments with
	// it: nothing is left to let in, or to let into.
	t.Col(&a.User).OnDelete(storm.Cascade)
	t.Col(&a.Organization).OnDelete(storm.Cascade)
	t.Col(&a.Role).Size(64)
	t.Col(&a.Reason).Size(1024)
	// Every request a team member makes reads theirs that are still open.
	t.Index(&a.User, &a.ExpiresAt).Where("(ended_at IS NULL)").Named("ix_platform_assignments_open")
	// An organization lists who was let in, newest first.
	t.Index(&a.Organization, storm.Desc(&a.CreatedAt)).Named("ix_platform_assignments_organization")
}
