package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// OrganizationRetentionRepository keeps the retention periods organizations
// give each kind of their data. A change is a new row and nothing is ever
// rewritten, so the rows of a kind are its history.
type OrganizationRetentionRepository interface {
	// Set records a change. The organization must be the caller's.
	Set(ctx context.Context, change entities.OrganizationRetention) (entities.OrganizationRetention, error)
	// History lists the changes to one kind of one organization, newest
	// first.
	History(ctx context.Context, organizationID uuid.UUID, kind entities.RetentionKind, limit int64) ([]entities.OrganizationRetention, error)
	// InForce is every organization's periods in force at now. It spans every
	// tenant, so only the system context may read it.
	InForce(ctx context.Context, now time.Time) (entities.RetentionPolicy, error)
	// ProjectsOf is the projects of each of organizations, read from the
	// main database, where every project is kept. System context only.
	ProjectsOf(ctx context.Context, organizations []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error)
	// OrganizationsOfProjects is the organization of every project, read
	// from the main database. System context only.
	OrganizationsOfProjects(ctx context.Context) (map[uuid.UUID]uuid.UUID, error)
}
