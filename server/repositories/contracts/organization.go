package contracts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
)

// OrganizationRepository defines the methods to interact with organizations.
type OrganizationRepository interface {
	Get(ctx context.Context, id uuid.UUID) (models.OrganizationModel, error)
	List(ctx context.Context) ([]models.OrganizationModel, error)
	// ListByIDs returns the organizations with these ids, whichever one the
	// request is for. Pass only the verified principal's memberships.
	ListByIDs(ctx context.Context, ids []uuid.UUID) ([]models.OrganizationModel, error)
	Create(ctx context.Context, o models.OrganizationModel) error
	Update(ctx context.Context, o models.OrganizationModel) error
	Delete(ctx context.Context, id uuid.UUID) error

	// Count is how many organizations the installation holds, whoever asks.
	Count(ctx context.Context) (int64, error)

	// ListForPlatform is every organization on the installation, by name, as
	// the platform team sees it. Unscoped: the caller decides who may ask.
	ListForPlatform(ctx context.Context) ([]entities.PlatformOrganization, error)
	// Suspend marks a running organization suspended. One already suspended
	// is refused with apierr.ErrInvalidArgument, one that does not exist with
	// apierr.ErrNotFound.
	Suspend(ctx context.Context, id uuid.UUID, by, reason string, at time.Time) error
	// Reactivate lets a suspended organization run again, and says when it
	// was suspended. One that is not suspended is refused with
	// apierr.ErrInvalidArgument.
	Reactivate(ctx context.Context, id uuid.UUID) (time.Time, error)
	// DeleteSuspended deletes a suspended organization whose name is name,
	// with its memberships, groups and assignments. One that is not
	// suspended, is called otherwise, or still has a project is refused with
	// apierr.ErrInvalidArgument; one that does not exist with
	// apierr.ErrNotFound. Unscoped: the caller decides who may ask.
	DeleteSuspended(ctx context.Context, id uuid.UUID, name string) error
	// SuspendedIDs is the suspended organizations, read at most every few
	// seconds.
	SuspendedIDs(ctx context.Context) ([]uuid.UUID, error)
}
