package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// OrganizationGroupRepository keeps how an organization's groups sit inside
// one another and who leads them.
type OrganizationGroupRepository interface {
	// List returns every group of the organization, by name.
	List(ctx context.Context, organizationID uuid.UUID) ([]entities.OrganizationGroup, error)
	// Members lists the people in one of the organization's groups, by
	// username.
	Members(ctx context.Context, organizationID, groupID uuid.UUID) ([]entities.GroupMember, error)
	// Create makes a group that belongs to the organization and no one
	// project. A name another of its groups has is refused.
	Create(ctx context.Context, organizationID uuid.UUID, group entities.NewGroup) (entities.OrganizationGroup, error)
	// Delete removes a group. It is refused while a project's people scope
	// uses it or an unclaimed task is offered to it. Groups inside it move up.
	Delete(ctx context.Context, organizationID, groupID uuid.UUID) error
	// Change sets a group's kind or moves it. A move that would put a group
	// inside itself or past the deepest a tree may go is refused.
	Change(ctx context.Context, organizationID, groupID uuid.UUID, change entities.GroupChange) (entities.OrganizationGroup, error)
	// SetMember puts a person in a group, or changes their position in it:
	// their part, title, manager and dates. With Main, the group becomes
	// their only main group in the organization. A manager who is not one of
	// the organization's people, or is the person themselves, is refused.
	SetMember(ctx context.Context, organizationID, groupID, personID uuid.UUID, position entities.Position) error
	// RemoveMember takes a person out of a group. Not being in it is not an
	// error.
	RemoveMember(ctx context.Context, organizationID, groupID, personID uuid.UUID) error
	// People returns one page of the organization's people by username,
	// those whose username, name or email contains search when it is set.
	People(ctx context.Context, organizationID uuid.UUID, search string, p Pagination) (Page[entities.OrganizationPerson], error)
	// EveryPerson returns every live person of the organization with their
	// field values: what finding duplicates compares.
	EveryPerson(ctx context.Context, organizationID uuid.UUID) ([]entities.WorkflowUser, error)
	// MergePeople folds records that are one person into one of them. With
	// apply false it says what the merge would do and changes nothing.
	MergePeople(ctx context.Context, organizationID uuid.UUID, merge entities.PeopleMerge, apply bool) (entities.PeopleMergeResult, error)
	// DeletePerson removes a person from the organization, and so from
	// every project and group. Another organization's person is not found.
	DeletePerson(ctx context.Context, organizationID, personID uuid.UUID) error
}

// PersonShareRepository keeps the people one organization shares with
// another. Every call is made for one organization, the caller's.
type PersonShareRepository interface {
	// Share shares one of the organization's own people with another
	// organization. It waits for that organization to accept.
	Share(ctx context.Context, from, personID, to uuid.UUID, by string) (entities.PersonShare, error)
	// List returns the organization's shares, both ways.
	List(ctx context.Context, organizationID uuid.UUID) (entities.PersonShares, error)
	// Accept takes a share made with the organization.
	Accept(ctx context.Context, organizationID, shareID uuid.UUID, by string) (entities.PersonShare, error)
	// End ends a share from either side, or with apply false says what
	// ending it would take from the receiving organization.
	End(ctx context.Context, organizationID, shareID uuid.UUID, apply bool) (entities.ShareEnding, error)
	// Unlink forgets the receiving organization's own id and email for a
	// person shared with it, and who linked them, so its next import asks
	// again. The share, the person's groups and their fields stay.
	Unlink(ctx context.Context, organizationID, personID uuid.UUID) error
}
