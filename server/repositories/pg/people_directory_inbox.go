package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
)

// PositionsIn reads the person's positions held now, kept to the groups the
// project can name, as GroupsOf is: a unit of another organization they are
// shared with never explains this project's work.
func (r *peopleDirectoryRepository) PositionsIn(ctx context.Context, personID, projectID uuid.UUID) ([]entities.TaskPosition, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.Eq(personID)))
	if err != nil {
		return nil, fmt.Errorf("could not read the positions of person %s: %w", personID, err)
	}
	memberships = onlyHeld(memberships, time.Now())
	if len(memberships) == 0 {
		return nil, nil
	}
	ids := make([][16]byte, 0, len(memberships))
	for _, m := range memberships {
		ids = append(ids, m.WorkflowGroupID)
	}
	nameable, err := projectGroups(ctx, ex, projectID, workflowgroup.New().Where(workflowgroup.ID.In(ids...)))
	if err != nil {
		return nil, err
	}
	groups, err := everyRow[workflowgroup.Row](ctx, ex, nameable)
	if err != nil {
		return nil, fmt.Errorf("could not read the units of person %s: %w", personID, err)
	}
	byID := make(map[[16]byte]workflowgroup.Row, len(groups))
	for _, g := range groups {
		byID[g.ID] = g
	}
	out := make([]entities.TaskPosition, 0, len(memberships))
	for _, m := range memberships {
		g, ok := byID[m.WorkflowGroupID]
		if !ok {
			continue
		}
		out = append(out, entities.TaskPosition{
			GroupID: g.ID, GroupName: g.Name, Kind: valueOr(g.Kind),
			Head: m.Role == entities.GroupRoleHead, Title: valueOr(m.Title),
		})
	}
	slices.SortFunc(out, func(a, b entities.TaskPosition) int { return strings.Compare(a.GroupName, b.GroupName) })
	return out, nil
}

// AddressesIn reads the accepted shares of the people with the project's
// organization, and keeps the addresses it recorded on them.
func (r *peopleDirectoryRepository) AddressesIn(ctx context.Context, projectID uuid.UUID, people []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(people) == 0 {
		return out, nil
	}
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	ids := make([][16]byte, len(people))
	for i, id := range people {
		ids[i] = id
	}
	shares, err := everyRow[personshare.Row](ctx, ex, personshare.New().Where(
		personshare.ToOrganizationID.Eq(organization),
		personshare.WorkflowUserID.In(ids...),
		personshare.AcceptedAt.IsNotNull()))
	if err != nil {
		return nil, fmt.Errorf("could not read the addresses of shared people: %w", err)
	}
	for _, s := range shares {
		if email, ok := s.Email.Get(); ok && strings.TrimSpace(email) != "" {
			out[s.WorkflowUserID] = email
		}
	}
	return out, nil
}
