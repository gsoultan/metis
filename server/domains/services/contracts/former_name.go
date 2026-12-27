package contracts

import (
	"context"

	"github.com/google/uuid"
)

// FormerNameService answers for the names people and units had before they
// were renamed, which processes written against them still use.
type FormerNameService interface {
	// CurrentNames maps each of names that is somebody's former name (or a
	// unit's, as kind says) in the project, and that nobody has now, to what
	// they are called now. Names nobody had are left out.
	CurrentNames(ctx context.Context, projectID uuid.UUID, kind string, names []string) (map[string]string, error)
	// ForgetFormerName lets a former name of a person or a unit go: processes
	// naming it then reach nobody, and somebody else can be given it.
	ForgetFormerName(ctx context.Context, organizationID, ownerID uuid.UUID, kind, name string) error
}
