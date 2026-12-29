package contracts

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// PersonalKeyPolicyRepository keeps how each organization lets its people make
// their own API keys.
type PersonalKeyPolicyRepository interface {
	// Get returns the organization's policy, or the default when it set none.
	Get(ctx context.Context, organizationID uuid.UUID) (entities.PersonalKeyPolicy, error)
	// Put records the organization's policy, making or replacing its row.
	Put(ctx context.Context, policy entities.PersonalKeyPolicy) error
	// OrganizationOf returns the organization a project belongs to, so a
	// person's key is read by their home project's organization.
	// apierr.ErrNotFound when there is no such project.
	OrganizationOf(ctx context.Context, projectID uuid.UUID) (uuid.UUID, error)
}
