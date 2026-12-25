package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowrole"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/metis/server/repositories/store/workflowuserrole"
	"github.com/gsoultan/storm/v2/runtime"
)

// placeOf is where people sit in one organization: each person's positions
// in its units and the roles they hold there.
type placeOf struct {
	positions map[[16]byte][]entities.PersonPosition
	roles     map[[16]byte][]string
	// fromDirectory is the roles of roles a directory sync gave.
	fromDirectory map[[16]byte][]string
}

// readPlaces reads the positions and roles of people in one organization, in
// four queries whatever the number of people: their memberships of the
// organization's units, the managers those name, and their roles.
func readPlaces(ctx context.Context, ex runtime.Executor, organizationID [16]byte, people [][16]byte, now time.Time) (placeOf, error) {
	out := placeOf{positions: map[[16]byte][]entities.PersonPosition{}, roles: map[[16]byte][]string{}, fromDirectory: map[[16]byte][]string{}}
	if len(people) == 0 {
		return out, nil
	}
	groups, err := organizationGroups(ctx, ex, organizationID)
	if err != nil {
		return out, err
	}
	if err := readPositions(ctx, ex, groups, people, now, out.positions); err != nil {
		return out, err
	}
	if err := readRoles(ctx, ex, organizationID, people, out.roles, out.fromDirectory); err != nil {
		return out, err
	}
	return out, nil
}

func readPositions(ctx context.Context, ex runtime.Executor, groups []workflowgroup.Row, people [][16]byte, now time.Time, into map[[16]byte][]entities.PersonPosition) error {
	if len(groups) == 0 {
		return nil
	}
	names := make(map[[16]byte]string, len(groups))
	ids := make([][16]byte, 0, len(groups))
	for _, g := range groups {
		names[g.ID] = g.Name
		ids = append(ids, g.ID)
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex, workflowgroupmembership.New().Where(
		workflowgroupmembership.WorkflowUserID.In(people...),
		workflowgroupmembership.WorkflowGroupID.In(ids...),
	))
	if err != nil {
		return fmt.Errorf("could not read the people's positions: %w", err)
	}
	managers, err := managersOf(ctx, ex, memberships)
	if err != nil {
		return err
	}
	for _, m := range memberships {
		into[m.WorkflowUserID] = append(into[m.WorkflowUserID], positionFrom(m, names[m.WorkflowGroupID], managers, now))
	}
	for person := range into {
		slices.SortFunc(into[person], func(a, b entities.PersonPosition) int { return strings.Compare(a.GroupName, b.GroupName) })
	}
	return nil
}

// managersOf reads the people the memberships name as who their holders
// report to, by id.
func managersOf(ctx context.Context, ex runtime.Executor, memberships []workflowgroupmembership.Row) (map[[16]byte]entities.PersonRef, error) {
	var ids [][16]byte
	for _, m := range memberships {
		if id, ok := m.ReportsToID.Get(); ok {
			ids = append(ids, id)
		}
	}
	out := map[[16]byte]entities.PersonRef{}
	if len(ids) == 0 {
		return out, nil
	}
	ids = slices.Compact(slices.SortedFunc(slices.Values(ids), compareKeys))
	rows, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().Where(workflowuser.ID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read who people report to: %w", err)
	}
	for _, p := range rows {
		out[p.ID] = entities.PersonRef{ID: p.ID, Username: p.Username, DisplayName: valueOr(p.DisplayName)}
	}
	return out, nil
}

func positionFrom(m workflowgroupmembership.Row, group string, managers map[[16]byte]entities.PersonRef, now time.Time) entities.PersonPosition {
	p := entities.PersonPosition{
		GroupID: m.WorkflowGroupID, GroupName: group, Head: m.Role == entities.GroupRoleHead, Main: m.Main,
		Title: valueOr(m.Title), ValidFrom: timeOrNil(m.ValidFrom), ValidUntil: timeOrNil(m.ValidUntil),
		FromDirectory: m.FromDirectory,
	}
	if id, ok := m.ReportsToID.Get(); ok {
		if manager, found := managers[id]; found {
			p.ReportsTo = &manager
		}
	}
	p.Held = entities.HeldAt(now, p.ValidFrom, p.ValidUntil)
	return p
}

func readRoles(ctx context.Context, ex runtime.Executor, organizationID [16]byte, people [][16]byte, into, fromDirectory map[[16]byte][]string) error {
	held, err := everyRow[workflowuserrole.Row](ctx, ex, workflowuserrole.New().Where(workflowuserrole.WorkflowUserID.In(people...)))
	if err != nil {
		return fmt.Errorf("could not read the people's roles: %w", err)
	}
	if len(held) == 0 {
		return nil
	}
	roles, err := organizationRoles(ctx, ex, organizationID)
	if err != nil {
		return err
	}
	names := make(map[[16]byte]string, len(roles))
	for _, r := range roles {
		names[r.ID] = r.Name
	}
	for _, h := range held {
		// A role of another organization, held by somebody it shares, is
		// not this organization's to read.
		if name, ok := names[h.WorkflowRoleID]; ok {
			into[h.WorkflowUserID] = append(into[h.WorkflowUserID], name)
			if h.FromDirectory {
				fromDirectory[h.WorkflowUserID] = append(fromDirectory[h.WorkflowUserID], name)
			}
		}
	}
	for person := range into {
		slices.Sort(into[person])
		slices.Sort(fromDirectory[person])
	}
	return nil
}

// organizationRoles reads every role of the organization, by name.
func organizationRoles(ctx context.Context, ex runtime.Executor, organizationID [16]byte) ([]workflowrole.Row, error) {
	roles, err := everyRow[workflowrole.Row](ctx, ex, workflowrole.New().Where(workflowrole.OrganizationID.Eq(organizationID)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's roles: %w", err)
	}
	slices.SortFunc(roles, func(a, b workflowrole.Row) int { return strings.Compare(a.Name, b.Name) })
	return roles, nil
}

// placePeople fills the positions and roles of people read for one
// organization's project. A whole project's people are read in chunks, so no
// query carries more ids than PostgreSQL takes as parameters.
func placePeople(ctx context.Context, ex runtime.Executor, organizationID [16]byte, people []entities.WorkflowUser) error {
	now := time.Now()
	for chunk := range slices.Chunk(people, groupNamesChunk) {
		ids := make([][16]byte, 0, len(chunk))
		for _, p := range chunk {
			ids = append(ids, p.ID)
		}
		places, err := readPlaces(ctx, ex, organizationID, ids, now)
		if err != nil {
			return err
		}
		for i := range chunk {
			chunk[i].Positions = places.positions[chunk[i].ID]
			chunk[i].Roles = places.roles[chunk[i].ID]
			chunk[i].DirectoryRoles = places.fromDirectory[chunk[i].ID]
		}
	}
	return nil
}

func timeOrNil(n runtime.Null[time.Time]) *time.Time {
	if t, ok := n.Get(); ok {
		return &t
	}
	return nil
}

// emptyIfNil is s, or an empty slice for nil, so a list reads as [] rather
// than null.
func emptyIfNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// heldNow reports whether a membership is a position its person holds now:
// one whose dates, if it has any, take in now. An ended position no longer
// puts its person in the unit for who does a task.
func heldNow(m workflowgroupmembership.Row, now time.Time) bool {
	return entities.HeldAt(now, timeOrNil(m.ValidFrom), timeOrNil(m.ValidUntil))
}

// onlyHeld keeps the memberships held now.
func onlyHeld(rows []workflowgroupmembership.Row, now time.Time) []workflowgroupmembership.Row {
	out := rows[:0]
	for _, m := range rows {
		if heldNow(m, now) {
			out = append(out, m)
		}
	}
	return out
}
