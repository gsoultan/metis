package contracts

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// SharedPersonLinkRepository lets a project's directory import find the
// people other organizations share with its organization, so a row naming
// one of them reaches that person rather than making a second one.
type SharedPersonLinkRepository interface {
	// SharedWith returns the people other organizations share with the
	// project's organization that it accepted.
	SharedWith(ctx context.Context, projectID uuid.UUID) ([]entities.SharedPerson, error)
	// Link puts a shared person on the project's list and records the
	// externalID and email given as the organization's own for them; an
	// empty one leaves what was recorded. The first time either is recorded,
	// by and via say who linked them and through which import. linked is
	// true when the project did not reach them through its list before.
	Link(ctx context.Context, projectID, personID uuid.UUID, externalID, email string, by, via string) (linked bool, err error)
}
