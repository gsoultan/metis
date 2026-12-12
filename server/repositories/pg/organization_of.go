package pg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/storm/v2/runtime"
)

// organizationOf is the organization a project belongs to: what a person,
// group, field or directory source made in the project is recorded under.
func organizationOf(ctx context.Context, ex runtime.Executor, projectID uuid.UUID) ([16]byte, error) {
	row, found, err := project.New().Where(project.ID.Eq(projectID)).One(ctx, ex)
	if err != nil {
		return [16]byte{}, fmt.Errorf("could not read the project: %w", err)
	}
	if !found {
		return [16]byte{}, fmt.Errorf("%w: no such project", apierr.ErrNotFound)
	}
	return row.OrganizationID, nil
}
