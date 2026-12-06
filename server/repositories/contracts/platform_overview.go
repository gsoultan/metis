package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// PlatformOverviewRepository reads what the platform team's overview shows.
// Installation-wide, so no tenant scope applies: the caller decides who may
// ask.
type PlatformOverviewRepository interface {
	// Databases is the main database and each environment's, as each answers
	// now. One that cannot be read says why, and the others are still read.
	Databases(ctx context.Context) []entities.PlatformDatabase
	// Jobs is the background work in the main database, as it stands at.
	Jobs(ctx context.Context, at time.Time) (entities.PlatformJobs, error)
	// Usage is each organization's members, administrators, projects,
	// running processes and waiting tasks. An organization with none of them
	// is left out.
	Usage(ctx context.Context, organizations []uuid.UUID) (map[uuid.UUID]entities.PlatformOrganizationUsage, error)
}
