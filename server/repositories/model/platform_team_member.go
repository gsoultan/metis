package model

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// PlatformTeamMember puts an account on the team that runs the installation:
// its one owner, or one of the super administrators the owner added.
//
// A row of its own rather than a role in User.Roles, because a role there is
// granted through the API by an organization's administrators, and running the
// installation must not be something any one organization can grant. Only the
// owner writes these rows, and the owner is the account that set the server
// up, or the one the operator names in METIS_PLATFORM_ADMINS.
type PlatformTeamMember struct {
	storm.Model

	User User
	// Role is OWNER or SUPER_ADMIN.
	Role string
	// GrantedBy is the username of whoever added the account, for the team
	// page; the audit log keeps the act itself.
	GrantedBy string
	// OwnershipOfferedAt is when the owner offered this super administrator
	// the ownership. The offer is taken up by the account it was made to, and
	// only while it stands.
	OwnershipOfferedAt *time.Time
}

func (m *PlatformTeamMember) Schema(t *storm.Table) {
	t.Name("platform_team")
	// Deleting an account takes it off the team, so a later account cannot
	// inherit a place on it.
	t.Col(&m.User).OnDelete(storm.Cascade)
	t.Index(&m.User).Unique().Named("ux_platform_team_user")
	t.Col(&m.Role).Size(16)
	t.Col(&m.GrantedBy).Size(255)
	// One owner, which the database holds to rather than whoever remembered
	// to check: a handover that ran twice must not leave two.
	t.Index(&m.Role).Unique().Where("((role)::text = 'OWNER'::text)").Named("ux_platform_team_owner")
}
