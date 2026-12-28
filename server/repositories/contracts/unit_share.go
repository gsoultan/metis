package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// UnitShareRepository keeps the units one organization shares with another.
// While a unit share stands, everybody in the unit is shared through it.
type UnitShareRepository interface {
	// Share shares one of the organization's units with another
	// organization. The share waits for that organization to accept it.
	Share(ctx context.Context, from, unitID, to uuid.UUID, by string) (entities.UnitShare, error)
	// List returns the organization's unit shares, both ways.
	List(ctx context.Context, organizationID uuid.UUID) (entities.UnitShares, error)
	// Accept takes a unit share made with the organization, and shares
	// everybody in the unit.
	Accept(ctx context.Context, organizationID, shareID uuid.UUID, by string) (entities.UnitShare, error)
	// End ends a unit share from either side, or with apply false says
	// what ending it would take.
	End(ctx context.Context, organizationID, shareID uuid.UUID, apply bool) (entities.UnitShareEnding, error)
}
