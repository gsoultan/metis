package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowrole"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

type directoryPlacementRepository struct {
	conn  *db.Conn
	scope *conn
}

// NewDirectoryPlacementRepository returns the storm-backed writer of where a
// directory says people sit.
func NewDirectoryPlacementRepository(c *db.Conn) contracts.DirectoryPlacementRepository {
	return &directoryPlacementRepository{conn: c, scope: &conn{conn: c}}
}

// placing is what placing a batch reads once: the units and roles a name may
// mean, and the people the batch names.
type placing struct {
	organization uuid.UUID
	units        map[string]workflowgroup.Row
	unitIDs      [][16]byte
	unitNames    map[[16]byte]string
	roles        map[string]workflowrole.Row
	roleIDs      [][16]byte
	people       map[string]workflowuser.Row
}

func (r *directoryPlacementRepository) Place(ctx context.Context, projectID uuid.UUID, places []entities.DirectoryPlace) ([]entities.PlaceOutcome, error) {
	if len(places) == 0 {
		return nil, nil
	}
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]entities.PlaceOutcome, 0, len(places))
	if people.organization == [16]byte{} {
		for _, place := range places {
			out = append(out, entities.PlaceOutcome{Username: place.Username, Notes: []string{
				"the project belongs to no organization, so it keeps no units or roles to put them in",
			}})
		}
		return out, nil
	}
	p, err := readPlacing(ctx, ex, people, places)
	if err != nil {
		return nil, err
	}
	for _, place := range places {
		person, ok := p.person(place.Username)
		if !ok {
			continue
		}
		outcome := entities.PlaceOutcome{Username: place.Username}
		err := r.conn.Transact(ctx, func(txCtx context.Context) error {
			tx, err := r.conn.Executor(txCtx)
			if err != nil {
				return err
			}
			if place.Placed {
				if err := p.placePosition(txCtx, tx, person, place, &outcome); err != nil {
					return err
				}
				if err := syncUnitSharesOf(txCtx, tx, people.organization, person.ID); err != nil {
					return err
				}
			}
			if place.RolesSet {
				return p.placeRoles(txCtx, tx, person.ID, place.Roles, &outcome)
			}
			return nil
		})
		if err != nil {
			return out, fmt.Errorf("could not place %s: %w", place.Username, err)
		}
		out = append(out, outcome)
	}
	return out, nil
}

// readPlacing reads the organization's units the project may use, its roles,
// and the people the batch names as themselves or as a manager.
func readPlacing(ctx context.Context, ex runtime.Executor, people projectPeople, places []entities.DirectoryPlace) (placing, error) {
	p := placing{
		organization: people.organization,
		units:        map[string]workflowgroup.Row{},
		unitNames:    map[[16]byte]string{},
		roles:        map[string]workflowrole.Row{},
		people:       map[string]workflowuser.Row{},
	}
	groups, err := organizationGroups(ctx, ex, people.organization)
	if err != nil {
		return p, err
	}
	for _, g := range groups {
		p.unitIDs = append(p.unitIDs, g.ID)
		p.unitNames[g.ID] = g.Name
		owner, scoped := g.ProjectID.Get()
		if scoped && owner != people.project {
			// Another project's own unit: not this project's to fill.
			continue
		}
		key := strings.ToLower(g.Name)
		if _, taken := p.units[key]; !taken || scoped {
			// The project's own unit wins over the organization's of the
			// same name, as the nearer one.
			p.units[key] = g
		}
	}
	roles, err := organizationRoles(ctx, ex, people.organization)
	if err != nil {
		return p, err
	}
	for _, role := range roles {
		p.roles[strings.ToLower(role.Name)] = role
		p.roleIDs = append(p.roleIDs, role.ID)
	}
	var names []string
	for _, place := range places {
		names = append(names, place.Username)
		if place.ReportsTo != "" {
			names = append(names, strings.TrimSpace(place.ReportsTo))
		}
	}
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	for chunk := range slices.Chunk(names, groupNamesChunk) {
		rows, err := everyRow[workflowuser.Row](ctx, ex, people.reachable(workflowuser.New()).Where(workflowuser.Username.In(chunk...)))
		if err != nil {
			return p, fmt.Errorf("could not read the people to place: %w", err)
		}
		for _, row := range rows {
			p.people[row.Username] = row
		}
	}
	return p, nil
}

// person finds somebody the batch named by username.
func (p placing) person(username string) (workflowuser.Row, bool) {
	row, ok := p.people[strings.TrimSpace(username)]
	return row, ok
}

func (r *directoryPlacementRepository) MarkSynced(ctx context.Context, projectID, sourceID uuid.UUID, usernames []string, at time.Time) error {
	if len(usernames) == 0 {
		return nil
	}
	if err := r.scope.requireProjectInTenant(ctx, projectID); err != nil {
		return err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return err
	}
	var m workflowuser.Mut
	m.SetSyncedFromID(sourceID)
	m.SetSyncedAt(at)
	for chunk := range slices.Chunk(usernames, groupNamesChunk) {
		// people, not reachable: a person another organization shares is
		// that organization's to sync, and this source did not write them.
		if _, err := people.people(workflowuser.New()).Where(workflowuser.Username.In(chunk...)).UpdateAll(ctx, ex, m); err != nil {
			return fmt.Errorf("could not record the sync: %w", err)
		}
	}
	return nil
}
