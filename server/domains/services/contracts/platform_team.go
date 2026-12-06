package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PlatformTeamService is the platform team: the owner, who decides who else
// runs the installation, and the super administrators the owner added.
//
// The transport admits only the team to these methods, apart from
// PlatformStanding, which any signed-in account may ask about itself, and
// AcceptPlatformOwnership, which the account an offer was made to may take
// up. What only the owner may do the service refuses itself, because the
// owner's authority is a fact about the data and not about the route.
type PlatformTeamService interface {
	// PlatformRole is the account's place on the team: entities.PlatformOwner,
	// entities.PlatformSuperAdmin or "". An installation that has no owner is
	// given one before it answers. It is what the platform gate asks.
	PlatformRole(ctx context.Context, account uuid.UUID) (string, error)

	// PlatformStanding is what the signed-in account is on the platform.
	PlatformStanding(ctx context.Context) (entities.PlatformStanding, error)

	// ListPlatformTeam is the team, the owner first.
	ListPlatformTeam(ctx context.Context) ([]entities.PlatformTeamMember, error)

	// AddSuperAdmin puts an account on the team. The owner's alone.
	AddSuperAdmin(ctx context.Context, account uuid.UUID) error
	// CreateSuperAdmin makes a new account that belongs to no organization
	// and puts it on the team: a super administrator whose home is Global.
	// The owner's alone. It returns the new account's id.
	CreateSuperAdmin(ctx context.Context, account entities.User, password string) (uuid.UUID, error)
	// RemoveSuperAdmin takes a super administrator off the team. The owner's
	// alone; the owner is taken off only by handing the ownership on.
	RemoveSuperAdmin(ctx context.Context, account uuid.UUID) error

	// OfferPlatformOwnership offers the ownership to a super administrator,
	// who becomes the owner only by accepting. The owner's alone.
	OfferPlatformOwnership(ctx context.Context, to uuid.UUID) error
	// WithdrawPlatformOwnershipOffer withdraws the offer standing. The
	// owner's alone.
	WithdrawPlatformOwnershipOffer(ctx context.Context) error
	// AcceptPlatformOwnership makes the signed-in account, which an offer was
	// made to, the owner; the owner becomes a super administrator.
	AcceptPlatformOwnership(ctx context.Context) error
}

// PlatformOrganizationService is every organization on the installation, as
// the platform team runs them. The transport admits only the team.
type PlatformOrganizationService interface {
	// ListPlatformOrganizations is every organization, by name, with whether
	// it is suspended.
	ListPlatformOrganizations(ctx context.Context) ([]entities.PlatformOrganization, error)
	// SuspendOrganization stops an organization: nobody signs in to it,
	// nothing new starts, and its running processes wait — timers, jobs,
	// scheduled starts, webhook deliveries and external tasks are not handed
	// out — until it is reactivated. A reason is required.
	SuspendOrganization(ctx context.Context, id uuid.UUID, reason string) error
	// ReactivateOrganization lets a suspended organization run again; what
	// waited is taken as it falls due.
	ReactivateOrganization(ctx context.Context, id uuid.UUID) error

	// CreatePlatformOrganization makes an organization with its first
	// administrator, an account that exists or a new one. The caller does not
	// join it: the team works in an organization only by assigning itself.
	// It returns the organization and its administrator's account id.
	CreatePlatformOrganization(ctx context.Context, name, description string,
		admin entities.OrganizationAdministrator) (entities.Organization, uuid.UUID, error)
	// AddOrganizationAdministrator makes an account, existing or new, an
	// administrator of the organization, without the caller joining it. The
	// organization's other administrators are told. It returns the account id.
	AddOrganizationAdministrator(ctx context.Context, organization uuid.UUID,
		admin entities.OrganizationAdministrator) (uuid.UUID, error)
	// DeletePlatformOrganization deletes a suspended organization that has no
	// project left. confirmName is its name, typed by whoever deletes it.
	DeletePlatformOrganization(ctx context.Context, organization uuid.UUID, confirmName string) error

	// PlatformOverview is the team's landing page: the servers, the
	// databases, the background work and each organization's use, as they
	// stand now.
	PlatformOverview(ctx context.Context) (entities.PlatformOverview, error)
}

// PlatformAssignmentService lets a member of the platform team into one
// organization: they belong to none, and see or change an organization's data
// only while assigned to it, with the role they chose, for at most
// entities.PlatformAssignmentMaxDays days. The organization's administrators
// are told, and read who was let in.
type PlatformAssignmentService interface {
	// AssignToOrganization assigns the signed-in team member to the
	// organization with the role, for days days (0 is the usual
	// entities.PlatformAssignmentDefaultDays), saying why. It replaces an
	// assignment to the same organization that is still open.
	AssignToOrganization(ctx context.Context, organization uuid.UUID, role, reason string, days int) (entities.PlatformAssignment, error)
	// EndAssignment ends the signed-in account's assignment to the
	// organization before its time.
	EndAssignment(ctx context.Context, organization uuid.UUID) error
	// ListMyAssignments is the signed-in team member's open assignments.
	ListMyAssignments(ctx context.Context) ([]entities.PlatformAssignment, error)
	// ListOrganizationAssignments is who of the team was let into the
	// organization, newest first. For the team.
	ListOrganizationAssignments(ctx context.Context, organization uuid.UUID) ([]entities.PlatformAssignment, error)
	// ListPlatformAccess is the same for the organization the request is
	// for, for its administrators.
	ListPlatformAccess(ctx context.Context) ([]entities.PlatformAssignment, error)
}
