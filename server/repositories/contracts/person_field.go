package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PersonFieldRepository stores the facts an organization keeps about its
// people: the fields an administrator defines. A person's values are on the
// person.
//
// The fields are the organization's, shared by its projects. A call that
// names a project acts on the fields of the project's organization.
type PersonFieldRepository interface {
	// ListByProject returns the fields of a project's organization in the
	// order they are shown.
	ListByProject(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error)
	// ListByOrganization returns an organization's fields in the order they
	// are shown.
	ListByOrganization(ctx context.Context, organizationID uuid.UUID) ([]entities.PersonField, error)
	// Save writes a field, replacing the organization's field with the same
	// key if there is one. The field names its organization, or the project
	// it is saved from. The key is how a field is named; it never changes.
	Save(ctx context.Context, field entities.PersonField) (entities.PersonField, error)
	// DeleteInProject removes the field of a project's organization by key,
	// and the organization's people's values for it. A key it has no field
	// for is not found.
	DeleteInProject(ctx context.Context, projectID uuid.UUID, key string) error
	// DeleteInOrganization is DeleteInProject for an organization named
	// directly.
	DeleteInOrganization(ctx context.Context, organizationID uuid.UUID, key string) error
}
