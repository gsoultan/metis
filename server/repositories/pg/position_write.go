package pg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/storm/v2/runtime"
)

// positionInsert is the upsert of one person's position in one group. Every
// column is assigned, so what is written is the position as asked for: a
// title left out is cleared, not kept.
func positionInsert(groupID, personID uuid.UUID, p entities.Position) *workflowgroupmembership.Ins {
	ins := workflowgroupmembership.Create()
	ins.SetWorkflowUserID(personID)
	ins.SetWorkflowGroupID(groupID)
	ins.SetRole(p.Role)
	ins.SetMain(p.Main)
	ins.SetFromDirectory(p.FromDirectory)
	setOrNullString(ins.SetTitle, ins.SetTitleNull, p.Title)
	if p.ReportsTo != nil {
		ins.SetReportsToID(*p.ReportsTo)
	} else {
		ins.SetReportsToIDNull()
	}
	if p.ValidFrom != nil {
		ins.SetValidFrom(*p.ValidFrom)
	} else {
		ins.SetValidFromNull()
	}
	if p.ValidUntil != nil {
		ins.SetValidUntil(*p.ValidUntil)
	} else {
		ins.SetValidUntilNull()
	}
	ins.OnConflictWorkflowUserIDWorkflowGroupID()
	return &ins
}

// checkManager refuses a manager who is not one of the organization's people,
// or who is the person themselves. A person whose manager is in turn managed
// by them is allowed: two positions can each lead the other's unit, and a
// rule that follows the chain stops when it comes back on itself.
func checkManager(ctx context.Context, ex runtime.Executor, organizationID, personID uuid.UUID, manager *uuid.UUID) error {
	if manager == nil {
		return nil
	}
	if *manager == personID {
		return apierr.Invalidf("a person cannot report to themselves")
	}
	n, err := countOfOrganization(ctx, ex, organizationID, [][16]byte{*manager})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: the person to report to is not in this organization", apierr.ErrNotFound)
	}
	return nil
}
