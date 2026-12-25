package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/metis/server/repositories/store/workflowuserrole"
	"github.com/gsoultan/storm/v2/runtime"
)

// placePosition puts a person in the unit their directory names, as their
// main position, with its title and manager. The position a directory gave
// before in another unit is ended: the person moved. A position made by hand
// is left as it is, unless it is in that unit, which it then becomes.
func (p placing) placePosition(ctx context.Context, ex runtime.Executor, person workflowuser.Row, place entities.DirectoryPlace, out *entities.PlaceOutcome) error {
	mine, err := everyRow[workflowgroupmembership.Row](ctx, ex, workflowgroupmembership.New().Where(
		workflowgroupmembership.WorkflowUserID.Eq(person.ID),
		workflowgroupmembership.WorkflowGroupID.In(p.unitIDs...),
	))
	if err != nil {
		return fmt.Errorf("could not read their positions: %w", err)
	}
	unit := strings.TrimSpace(place.Unit)
	if unit == "" {
		for _, m := range mine {
			if m.FromDirectory {
				if err := endPosition(ctx, ex, m); err != nil {
					return err
				}
				out.Changes = append(out.Changes, "left "+p.unitNames[m.WorkflowGroupID])
			}
		}
		if place.Title != "" || place.ReportsTo != "" {
			out.Notes = append(out.Notes, "the directory names no unit for them, so their title and manager were not set")
		}
		return nil
	}
	target, ok := p.units[strings.ToLower(unit)]
	if !ok {
		out.Notes = append(out.Notes, fmt.Sprintf("%s is not a unit; make it on the People page, then sync them again", unit))
		return nil
	}
	var before, there *workflowgroupmembership.Row
	for i := range mine {
		if mine[i].FromDirectory && before == nil {
			before = &mine[i]
		}
		if mine[i].WorkflowGroupID == target.ID {
			there = &mine[i]
		}
	}
	position := entities.Position{Role: entities.GroupRoleMember, Main: true, Title: strings.TrimSpace(place.Title), FromDirectory: true}
	if there != nil {
		position.Role = there.Role
		position.ValidFrom, position.ValidUntil = timeOrNil(there.ValidFrom), timeOrNil(there.ValidUntil)
	}
	position.ReportsTo = p.manager(person, place.ReportsTo, there, out)
	for _, m := range mine {
		if m.FromDirectory && m.WorkflowGroupID != target.ID {
			if err := endPosition(ctx, ex, m); err != nil {
				return err
			}
		}
	}
	if err := clearMainGroup(ctx, ex, p.organization, person.ID); err != nil {
		return err
	}
	if _, err := positionInsert(target.ID, person.ID, position).Insert(ctx, ex); err != nil {
		return fmt.Errorf("could not put them in %s: %w", target.Name, err)
	}
	p.sayMoved(before, there, target.ID, position, out)
	return nil
}

// manager is who a person reports to in the position their directory gives
// them. A manager the project does not have, or the person themselves, is
// said in their notes and leaves the manager they had there.
func (p placing) manager(person workflowuser.Row, named string, there *workflowgroupmembership.Row, out *entities.PlaceOutcome) *uuid.UUID {
	var kept *uuid.UUID
	if there != nil {
		if id, ok := there.ReportsToID.Get(); ok {
			u := uuid.UUID(id)
			kept = &u
		}
	}
	named = strings.TrimSpace(named)
	if named == "" {
		return nil
	}
	manager, ok := p.person(named)
	switch {
	case !ok:
		out.Notes = append(out.Notes, fmt.Sprintf("they report to %s, who is not in People; their manager was kept", named))
		return kept
	case manager.ID == person.ID:
		out.Notes = append(out.Notes, "the directory says they report to themselves; their manager was kept")
		return kept
	}
	id := uuid.UUID(manager.ID)
	return &id
}

// sayMoved writes what placing changed: the unit, the title and the manager.
func (p placing) sayMoved(before, there *workflowgroupmembership.Row, target [16]byte, position entities.Position, out *entities.PlaceOutcome) {
	name := p.unitNames[target]
	switch {
	case before == nil && there == nil:
		out.Changes = append(out.Changes, "placed in "+name)
	case before != nil && before.WorkflowGroupID != target:
		out.Moved = true
		out.Changes = append(out.Changes, fmt.Sprintf("moved from %s to %s", p.unitNames[before.WorkflowGroupID], name))
	}
	old := there
	if old == nil {
		old = before
	}
	if title := valueOr(oldTitle(old)); position.Title != title && position.Title != "" {
		out.Changes = append(out.Changes, fmt.Sprintf("title %s", arrow(title, position.Title)))
	}
	if position.ReportsTo != nil && (old == nil || !sameManager(old, *position.ReportsTo)) {
		for username, row := range p.people {
			if uuid.UUID(row.ID) == *position.ReportsTo {
				out.Changes = append(out.Changes, "reports to "+username)
				break
			}
		}
	}
}

func oldTitle(m *workflowgroupmembership.Row) runtime.Null[string] {
	if m == nil {
		return runtime.Null[string]{}
	}
	return m.Title
}

func sameManager(m *workflowgroupmembership.Row, manager uuid.UUID) bool {
	id, ok := m.ReportsToID.Get()
	return ok && uuid.UUID(id) == manager
}

// arrow says a value changed from one thing to another, or was set.
func arrow(from, to string) string {
	if from == "" {
		return "set to " + to
	}
	return from + " → " + to
}

// endPosition removes a position a directory gave that it no longer names.
func endPosition(ctx context.Context, ex runtime.Executor, m workflowgroupmembership.Row) error {
	if _, err := workflowgroupmembership.New().Where(
		workflowgroupmembership.WorkflowUserID.Eq(m.WorkflowUserID),
		workflowgroupmembership.WorkflowGroupID.Eq(m.WorkflowGroupID),
	).DeleteAll(ctx, ex); err != nil {
		return fmt.Errorf("could not end the position the directory no longer names: %w", err)
	}
	return nil
}

// placeRoles makes the roles a directory gives a person what it names: a
// role it gave before and no longer names is taken away, one it names is
// given. A role given by hand stays, named or not.
func (p placing) placeRoles(ctx context.Context, ex runtime.Executor, personID [16]byte, names []string, out *entities.PlaceOutcome) error {
	want := map[[16]byte]string{}
	for _, name := range names {
		role, ok := p.roles[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			out.Notes = append(out.Notes, fmt.Sprintf("%s is not one of the organization's roles; make it on the People page, then sync them again", name))
			continue
		}
		want[role.ID] = role.Name
	}
	var held []workflowuserrole.Row
	if len(p.roleIDs) > 0 {
		rows, err := everyRow[workflowuserrole.Row](ctx, ex, workflowuserrole.New().Where(
			workflowuserrole.WorkflowUserID.Eq(personID),
			workflowuserrole.WorkflowRoleID.In(p.roleIDs...),
		))
		if err != nil {
			return fmt.Errorf("could not read their roles: %w", err)
		}
		held = rows
	}
	has := map[[16]byte]bool{}
	for _, h := range held {
		has[h.WorkflowRoleID] = true
		if _, named := want[h.WorkflowRoleID]; named || !h.FromDirectory {
			continue
		}
		if _, err := workflowuserrole.New().Where(
			workflowuserrole.WorkflowUserID.Eq(personID),
			workflowuserrole.WorkflowRoleID.Eq(h.WorkflowRoleID),
		).DeleteAll(ctx, ex); err != nil {
			return fmt.Errorf("could not take a role away: %w", err)
		}
		out.Changes = append(out.Changes, "no longer "+p.roleName(h.WorkflowRoleID))
	}
	added := make([]string, 0, len(want))
	for id, name := range want {
		if has[id] {
			continue
		}
		ins := workflowuserrole.Create()
		ins.SetWorkflowUserID(personID)
		ins.SetWorkflowRoleID(id)
		ins.SetFromDirectory(true)
		if _, err := ins.Insert(ctx, ex); err != nil {
			return fmt.Errorf("could not give them %s: %w", name, err)
		}
		added = append(added, name)
	}
	slices.Sort(added)
	for _, name := range added {
		out.Changes = append(out.Changes, "now "+name)
	}
	return nil
}

func (p placing) roleName(id [16]byte) string {
	for _, role := range p.roles {
		if role.ID == id {
			return role.Name
		}
	}
	return "a role"
}
