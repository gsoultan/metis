package contracts

import (
	"context"

	"github.com/gsoultan/metis/server/domains/entities"
)

// OrganizationRetentionService sets and reads how long the signed-in
// administrator's organization keeps each kind of its data.
//
// Setting a period is an administrator's, with a reason; every change is
// kept, with who made it and why. A shorter period waits
// entities.RetentionShorteningDelay before the sweep acts on it.
type OrganizationRetentionService interface {
	// SetOrganizationRetention gives kind a period of days (0 keeps for
	// ever), or with nil days returns it to the installation's setting.
	SetOrganizationRetention(ctx context.Context, kind entities.RetentionKind, days *int, reason string) (entities.OrganizationRetention, error)
	// OrganizationRetention is every kind's period: in force, waiting, the
	// installation's, and the shortest allowed.
	OrganizationRetention(ctx context.Context) ([]entities.RetentionSetting, error)
	// OrganizationRetentionHistory lists the changes to one kind, newest
	// first.
	OrganizationRetentionHistory(ctx context.Context, kind entities.RetentionKind) ([]entities.OrganizationRetention, error)
}
