package contracts

import (
	"context"

	"github.com/google/uuid"
)

// FormerNameRepository reads and lets go of the names people and groups had
// before they were renamed. Renames keep them; see entities.FormerNamePerson.
type FormerNameRepository interface {
	// CurrentNames maps each of names that nobody of that kind the project
	// can give work to is called now, and that is a former name of somebody
	// (or of a group) the project can, to what they are called now. A name
	// somebody has now is theirs, and left out.
	CurrentNames(ctx context.Context, projectID uuid.UUID, kind string, names []string) (map[string]string, error)
	// Forget lets one of a person's or a group's former names go: processes
	// naming it then name nobody, and somebody else can be given it. A name
	// that is not one of theirs is not found.
	Forget(ctx context.Context, organizationID, ownerID uuid.UUID, kind, name string) error
}
