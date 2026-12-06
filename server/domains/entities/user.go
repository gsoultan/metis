package entities

import (
	"time"

	"github.com/google/uuid"
)

// User represents a user in the system.
type User struct {
	ID            uuid.UUID       `json:"id"`
	Organizations []*Organization `json:"organizations,omitzero"`
	Projects      []*Project      `json:"projects,omitzero"`
	Username      string          `json:"username"`
	FullName      string          `json:"full_name"`
	DisplayName   string          `json:"display_name"`
	Organization  *Organization   `json:"organization,omitzero"`
	Email         string          `json:"email"`

	// Roles are the account's global roles: it holds them in every
	// organization it belongs to.
	Roles     []string  `json:"roles"`
	CreatedAt time.Time `json:"created_at,omitzero"`

	// RolesByOrganization are the roles the account holds in one organization
	// alone, by organization: granted there, and acting only in a request for
	// it. RolesIn says what the account acts with in an organization.
	//
	// Never written out. The account is listed to every organization it
	// belongs to, and what it holds in one of them is not the others' to read.
	RolesByOrganization map[uuid.UUID][]string `json:"-"`

	// GroupRolesByOrganization are the roles the account holds through the
	// groups it is in, by the organization each group belongs to. Read only
	// when a request is authenticated, and only for the organizations the
	// account is still a member of: a group grants its roles in its own
	// organization and nowhere else.
	//
	// Kept apart from RolesByOrganization because nothing writes them back:
	// the directory shows, and SetOrganizationRoles replaces, what was granted
	// to the account itself. A group's roles change with the group.
	GroupRolesByOrganization map[uuid.UUID][]string `json:"-"`

	// AssignedRolesByOrganization is the role a platform team member acts
	// with in each organization they assigned themselves to, while the
	// assignment is open. The organization is among Organizations for as
	// long. Read when a request is authenticated, never written back.
	AssignedRolesByOrganization map[uuid.UUID][]string `json:"-"`

	// SuspendedOrganizations are the account's organizations the platform
	// team suspended, as the request found them. A request for one of them is
	// refused, apart from a worker finishing a task it already holds.
	SuspendedOrganizations []uuid.UUID `json:"-"`

	// OrganizationRoles are the roles the account holds in the organization it
	// was read for — the one the request is in — and nowhere else: the part of
	// RolesByOrganization that organization's own directory shows. Filled by
	// the reads that answer a request. Creating an account reads it as the
	// roles to hold in the organization the account is created in; every other
	// write ignores it, since roles in an organization are granted by
	// OrganizationRoleGrants.SetOrganizationRoles.
	OrganizationRoles []string `json:"organization_roles,omitzero"`

	// IdentityProvider is the issuer this account signs in through. Empty for
	// a local account, which signs in with a password held here; set, the
	// password lives at the provider and nothing here can change it.
	IdentityProvider string `json:"identity_provider,omitzero"`

	// IntegrationKey is the organization's integration key the request was
	// made with, when it was made with one; uuid.Nil for an account. A key
	// acts as a principal of its own, in its organization alone and with the
	// roles it was given, and is not an account: nothing that changes an
	// account, or makes or revokes keys, takes it.
	IntegrationKey uuid.UUID `json:"-"`
}

// ViaIntegrationKey reports whether the principal is an organization's
// integration key rather than an account.
func (u User) ViaIntegrationKey() bool {
	return u.IntegrationKey != uuid.Nil
}
