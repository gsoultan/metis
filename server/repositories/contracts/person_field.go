package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PersonFieldRepository stores the facts a project keeps about its people:
// the fields an administrator defines. A person's values are on the person.
type PersonFieldRepository interface {
	// ListByProject returns a project's fields in the order they are shown.
	ListByProject(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error)
	// Save writes a field, replacing the project's field with the same key if
	// there is one. The key is how a field is named; it never changes.
	Save(ctx context.Context, field entities.PersonField) (entities.PersonField, error)
	// Delete removes a project's field by key. A key the project has no
	// field for is not found.
	Delete(ctx context.Context, projectID uuid.UUID, key string) error
}
