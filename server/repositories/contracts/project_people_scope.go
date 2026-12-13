package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// ProjectPeopleScopeRepository keeps which of an organization's people each
// of its projects can give work to.
type ProjectPeopleScopeRepository interface {
	// Get returns a project's scope. A project with none stored is picked,
	// with the people on its list.
	Get(ctx context.Context, projectID uuid.UUID) (entities.PeopleScope, error)
	// Impact works out what setting scope would do, and with apply sets it,
	// in one transaction so what is reported is what was done. A group or
	// person outside the project's organization is refused.
	Impact(ctx context.Context, projectID uuid.UUID, scope entities.PeopleScope, apply bool) (entities.PeopleScopeImpact, error)
}
