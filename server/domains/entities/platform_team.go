package entities

import (
	"time"

	"github.com/google/uuid"
)

// The places on the platform team, which runs the installation above every
// organization. Not roles in User.Roles: those are granted through the API by
// an organization's administrators, and these must not be grantable by any one
// organization.
const (
	// PlatformOwner is the one account that runs the installation and decides
	// who else does: it adds and removes super administrators, and hands the
	// ownership to one of them.
	PlatformOwner = "OWNER"

	// PlatformSuperAdmin runs the platform — organizations and their
	// administrators, servers, upgrades and every platform setting — and
	// belongs to no organization.
	PlatformSuperAdmin = "SUPER_ADMIN"
)

// PlatformTeamMember is an account's place on the platform team.
type PlatformTeamMember struct {
	AccountID   uuid.UUID `json:"account_id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name,omitempty"`
	Email       string    `json:"email,omitempty"`
	// Role is PlatformOwner or PlatformSuperAdmin.
	Role      string    `json:"role"`
	GrantedBy string    `json:"granted_by,omitempty"`
	AddedAt   time.Time `json:"added_at"`
	// OwnershipOfferedAt is set while the owner's offer of the ownership to
	// this super administrator stands.
	OwnershipOfferedAt *time.Time `json:"ownership_offered_at,omitempty"`
}

// PlatformStanding is what the signed-in account is on the platform, for the
// web app to decide what to show: the Global entry and the platform pages are
// for the team only.
type PlatformStanding struct {
	// Role is PlatformOwner, PlatformSuperAdmin, or empty for an account that
	// is not on the team.
	Role string `json:"role,omitempty"`
	// NamedByOperator is an account the operator names in
	// METIS_PLATFORM_ADMINS. It has the owner's authority whatever Role says:
	// that list is the way back in when the owner's account is lost.
	NamedByOperator bool `json:"named_by_operator,omitempty"`
	// OwnershipOffered is an offer of the ownership waiting for this account
	// to accept it.
	OwnershipOffered bool `json:"ownership_offered,omitempty"`
}

// OnTeam reports whether the account may reach the platform at all.
func (s PlatformStanding) OnTeam() bool {
	return s.Role != "" || s.NamedByOperator
}

// ActsAsOwner reports whether the account has the owner's authority.
func (s PlatformStanding) ActsAsOwner() bool {
	return s.Role == PlatformOwner || s.NamedByOperator
}

// PlatformOrganization is an organization as the platform team sees it, in
// the list of every organization on the installation.
type PlatformOrganization struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	// SuspendedAt is set while the organization is suspended.
	SuspendedAt      *time.Time `json:"suspended_at,omitempty"`
	SuspendedBy      string     `json:"suspended_by,omitempty"`
	SuspensionReason string     `json:"suspension_reason,omitempty"`
}

// Suspended reports whether the platform team suspended the organization.
func (o PlatformOrganization) Suspended() bool { return o.SuspendedAt != nil }

// The longest and the usual time a platform team member is let into an
// organization.
const (
	PlatformAssignmentDefaultDays = 7
	PlatformAssignmentMaxDays     = 90
)

// PlatformAssignment lets a member of the platform team into one
// organization, with one role, until it expires or is ended.
type PlatformAssignment struct {
	ID               uuid.UUID  `json:"id"`
	AccountID        uuid.UUID  `json:"account_id"`
	Username         string     `json:"username,omitempty"`
	OrganizationID   uuid.UUID  `json:"organization_id"`
	OrganizationName string     `json:"organization_name,omitempty"`
	Role             string     `json:"role"`
	Reason           string     `json:"reason"`
	AssignedAt       time.Time  `json:"assigned_at"`
	ExpiresAt        time.Time  `json:"expires_at"`
	EndedAt          *time.Time `json:"ended_at,omitempty"`
}

// OpenAt reports whether the assignment lets its holder in at the time.
func (a PlatformAssignment) OpenAt(at time.Time) bool {
	return a.EndedAt == nil && at.Before(a.ExpiresAt)
}

// OrganizationAdministrator is who the platform team makes an organization's
// administrator: an account that exists, named by AccountID, or a new one,
// made in the organization with Username and Password.
type OrganizationAdministrator struct {
	AccountID   uuid.UUID
	Username    string
	DisplayName string
	Email       string
	Password    string `json:"-"`
}

// IsNew reports whether the administrator is an account still to be made.
func (a OrganizationAdministrator) IsNew() bool { return a.AccountID == uuid.Nil }

// PlatformOverview is what the platform team's landing page shows: the
// servers, the databases, the background work, and each organization's use.
type PlatformOverview struct {
	At            time.Time                   `json:"at"`
	Servers       []Machine                   `json:"servers"`
	Databases     []PlatformDatabase          `json:"databases"`
	Jobs          PlatformJobs                `json:"jobs"`
	Organizations []PlatformOrganizationUsage `json:"organizations"`
}

// PlatformDatabase is one database the installation keeps data in: the main
// one, or an environment's.
type PlatformDatabase struct {
	// Name is "main", or the environment's id.
	Name           string `json:"name"`
	SizeBytes      int64  `json:"size_bytes"`
	Connections    int64  `json:"connections"`
	MaxConnections int64  `json:"max_connections"`
	// PoolInUse and PoolSize are this server's own connections to it.
	PoolInUse int32 `json:"pool_in_use"`
	PoolSize  int32 `json:"pool_size"`
	// Error says why it could not be read; the rest is then zero.
	Error string `json:"error,omitempty"`
}

// PlatformJobs is the background work in the main database.
type PlatformJobs struct {
	// Waiting is due and not yet taken; OldestWaitingSince is when the one
	// waiting longest fell due.
	Waiting            int64      `json:"waiting"`
	OldestWaitingSince *time.Time `json:"oldest_waiting_since,omitempty"`
	Running            int64      `json:"running"`
	Failed             int64      `json:"failed"`
}

// PlatformOrganizationUsage is one organization's share of the installation.
type PlatformOrganizationUsage struct {
	ID               uuid.UUID `json:"id"`
	Name             string    `json:"name"`
	Suspended        bool      `json:"suspended,omitempty"`
	Members          int64     `json:"members"`
	Administrators   int64     `json:"administrators"`
	Projects         int64     `json:"projects"`
	RunningProcesses int64     `json:"running_processes"`
	WaitingTasks     int64     `json:"waiting_tasks"`
}
