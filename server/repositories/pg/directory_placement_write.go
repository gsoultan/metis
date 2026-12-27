package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/metis/server/repositories/store/workflowuserrole"
	"github.com/gsoultan/storm/v2/runtime"
)

// placePosition puts somebody in the positions their directory gives them:
// the main one, and any others when the directory lists them once per
// position. A position the directory gave before and no longer names ends; a
// position given by hand stays. A unit the organization does not have is
// noted, and while one is missing no position the directory gave ends, since
// the directory may have meant it.
func (p placing) placePosition(ctx context.Context, ex runtime.Executor, person workflowuser.Row, place entities.DirectoryPlace, out *entities.PlaceOutcome) error {
	mine, err := everyRow[workflowgroupmembership.Row](ctx, ex, workflowgroupmembership.New().Where(
		workflowgroupmembership.WorkflowUserID.Eq(person.ID),
		workflowgroupmembership.WorkflowGroupID.In(p.unitIDs...),
	))
	if err != nil {
		return fmt.Errorf("could not read their positions: %w", err)
	}
	if strings.TrimSpace(place.Unit) == "" {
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
	wanted := append([]entities.DirectoryPosition{{Unit: place.Unit, Title: place.Title, ReportsTo: place.ReportsTo}}, place.Also...)
	type target struct {
		unit     workflowgroup.Row
		position entities.DirectoryPosition
	}
	var targets []target
	missing := false
	for _, w := range wanted {
		unit, ok := p.units[strings.ToLower(strings.TrimSpace(w.Unit))]
		if !ok {
			out.Notes = append(out.Notes, fmt.Sprintf("%s is not a unit; make it on the People page, then sync them again", strings.TrimSpace(w.Unit)))
			missing = true
			continue
		}
		targets = append(targets, target{unit, w})
	}
	if len(targets) == 0 || missing && len(place.Also) == 0 {
		return nil
	}
	held := map[[16]byte]*workflowgroupmembership.Row{}
	var before *workflowgroupmembership.Row
	for i := range mine {
		held[mine[i].WorkflowGroupID] = &mine[i]
		if mine[i].FromDirectory && (before == nil || mine[i].Main && !before.Main) {
			before = &mine[i]
		}
	}
	named := map[[16]byte]bool{}
	for _, t := range targets {
		named[t.unit.ID] = true
	}
	if !missing {
		for _, m := range mine {
			if !m.FromDirectory || named[m.WorkflowGroupID] {
				continue
			}
			if err := endPosition(ctx, ex, m); err != nil {
				return err
			}
			if before == nil || m.WorkflowGroupID != before.WorkflowGroupID || named[before.WorkflowGroupID] || len(place.Also) > 0 {
				out.Changes = append(out.Changes, "left "+p.unitNames[m.WorkflowGroupID])
			}
		}
	}
	if len(place.Also) > 0 && before != nil && !named[before.WorkflowGroupID] {
		// The unit of the position they held from the directory is gone
		// from it: they moved, as a single position's move is counted.
		out.Moved = true
	}
	if err := clearMainGroup(ctx, ex, p.organization, person.ID); err != nil {
		return err
	}
	for i, t := range targets {
		there := held[t.unit.ID]
		position := entities.Position{Role: entities.GroupRoleMember, Main: i == 0, Title: strings.TrimSpace(t.position.Title), FromDirectory: true}
		if there != nil {
			position.Role = there.Role
			position.ValidFrom, position.ValidUntil = timeOrNil(there.ValidFrom), timeOrNil(there.ValidUntil)
		}
		position.ReportsTo = p.manager(person, t.position.ReportsTo, there, out)
		if _, err := positionInsert(t.unit.ID, person.ID, position).Insert(ctx, ex); err != nil {
			return fmt.Errorf("could not put them in %s: %w", t.unit.Name, err)
		}
		if i == 0 && len(place.Also) == 0 {
			p.sayMoved(before, there, t.unit.ID, position, out)
			continue
		}
		p.sayAlso(there, t.unit.ID, position, out)
	}
	return nil
}

// sayAlso writes what placing one of several positions changed.
func (p placing) sayAlso(there *workflowgroupmembership.Row, unit [16]byte, position entities.Position, out *entities.PlaceOutcome) {
	name := p.unitNames[unit]
	if there == nil {
		out.Changes = append(out.Changes, "placed in "+name)
	}
	if title := valueOr(oldTitle(there)); position.Title != title && position.Title != "" {
		out.Changes = append(out.Changes, fmt.Sprintf("title in %s %s", name, arrow(title, position.Title)))
	}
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
