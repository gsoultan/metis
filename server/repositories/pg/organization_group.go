package pg

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/grouptree"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
)

type organizationGroupRepository struct {
	conn  *db.Conn
	scope *conn
}

// NewOrganizationGroupRepository returns the storm-backed store of how an
// organization's groups nest and who leads them.
func NewOrganizationGroupRepository(c *db.Conn) contracts.OrganizationGroupRepository {
	return &organizationGroupRepository{conn: c, scope: &conn{conn: c}}
}

func (r *organizationGroupRepository) List(ctx context.Context, organizationID uuid.UUID) ([]entities.OrganizationGroup, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := organizationGroups(ctx, ex, organizationID)
	if err != nil {
		return nil, err
	}
	memberships, people, err := membershipsOf(ctx, ex, organizationID, groups)
	if err != nil {
		return nil, err
	}
	formerNames, err := groupFormerNames(ctx, ex, organizationID, groups)
	if err != nil {
		return nil, err
	}
	out := make([]entities.OrganizationGroup, 0, len(groups))
	for _, g := range groups {
		group := organizationGroupFrom(g, memberships, people)
		group.FormerNames = append(group.FormerNames, formerNames[g.ID]...)
		out = append(out, group)
	}
	return out, nil
}

func (r *organizationGroupRepository) Members(ctx context.Context, organizationID, groupID uuid.UUID) ([]entities.GroupMember, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	group, err := groupOf(ctx, ex, organizationID, groupID)
	if err != nil {
		return nil, err
	}
	memberships, people, err := membershipsOf(ctx, ex, organizationID, []workflowgroup.Row{group})
	if err != nil {
		return nil, err
	}
	managers, err := managersOf(ctx, ex, memberships)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]entities.GroupMember, 0, len(memberships))
	for _, m := range memberships {
		person, ok := people[m.WorkflowUserID]
		if !ok {
			continue
		}
		position := positionFrom(m, group.Name, managers, now)
		out = append(out, entities.GroupMember{
			Person: person, Role: m.Role, Main: m.Main, Title: position.Title, ReportsTo: position.ReportsTo,
			ValidFrom: position.ValidFrom, ValidUntil: position.ValidUntil, Held: position.Held,
		})
	}
	slices.SortFunc(out, func(a, b entities.GroupMember) int { return strings.Compare(a.Person.Username, b.Person.Username) })
	return out, nil
}

// Change renames a group, moves it or sets its kind. It holds the organization's row
// for the length of the transaction, so two moves at once cannot each pass
// the loop check against a tree the other is changing.
func (r *organizationGroupRepository) Change(ctx context.Context, organizationID, groupID uuid.UUID, change entities.GroupChange) (entities.OrganizationGroup, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.OrganizationGroup{}, err
	}
	var changed entities.OrganizationGroup
	err := r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if _, _, err := organization.New().Where(organization.ID.Eq(organizationID)).ForUpdate().One(txCtx, ex); err != nil {
			return fmt.Errorf("could not hold the organization's groups: %w", err)
		}
		current, err := groupOf(txCtx, ex, organizationID, groupID)
		if err != nil {
			return err
		}
		var m workflowgroup.Mut
		if change.Name != nil {
			if err := renameGroup(txCtx, ex, organizationID, current, *change.Name, &m); err != nil {
				return err
			}
		}
		if err := applyGroupChange(txCtx, ex, organizationID, groupID, change, &m); err != nil {
			return err
		}
		if _, err := workflowgroup.New().Where(workflowgroup.ID.Eq(groupID)).UpdateAll(txCtx, ex, m); err != nil {
			return fmt.Errorf("could not change the group: %w", err)
		}
		// A unit moved into or out of a shared unit takes its people with it.
		if change.ToTop || change.Parent != nil {
			if err := syncEveryUnitShare(txCtx, ex, organizationID); err != nil {
				return err
			}
		}
		group, err := groupOf(txCtx, ex, organizationID, groupID)
		if err != nil {
			return err
		}
		memberships, people, err := membershipsOf(txCtx, ex, organizationID, []workflowgroup.Row{group})
		if err != nil {
			return err
		}
		formerNames, err := groupFormerNames(txCtx, ex, organizationID, []workflowgroup.Row{group})
		if err != nil {
			return err
		}
		changed = organizationGroupFrom(group, memberships, people)
		changed.FormerNames = append(changed.FormerNames, formerNames[group.ID]...)
		return nil
	})
	return changed, err
}

// applyGroupChange writes into m what change asks for, after checking a move
// against the organization's tree as it is now.
func applyGroupChange(ctx context.Context, ex runtime.Executor, organizationID, groupID uuid.UUID, change entities.GroupChange, m *workflowgroup.Mut) error {
	if change.Kind != nil {
		if *change.Kind == "" {
			m.SetKindNull()
		} else {
			m.SetKind(*change.Kind)
		}
	}
	switch {
	case change.ToTop:
		m.SetParentIDNull()
	case change.Parent != nil:
		groups, err := organizationGroups(ctx, ex, organizationID)
		if err != nil {
			return err
		}
		if err := treeOf(groups).CheckMove(groupID, *change.Parent); err != nil {
			return moveRefusal(err)
		}
		m.SetParentID(*change.Parent)
	}
	m.SetUpdatedAtNow()
	return nil
}

// moveRefusal says why a move was refused in the words an administrator
// reads.
func moveRefusal(err error) error {
	switch {
	case errors.Is(err, grouptree.ErrUnknownGroup):
		return apierr.Invalidf("the unit to move it into is not one of this organization's")
	case errors.Is(err, grouptree.ErrLoop):
		return apierr.Invalidf("a unit cannot sit inside itself or inside a unit within it")
	case errors.Is(err, grouptree.ErrTooDeep):
		return apierr.Invalidf("units can sit at most %d deep", grouptree.MaxDepth)
	default:
		return err
	}
}

func (r *organizationGroupRepository) SetMember(ctx context.Context, organizationID, groupID, personID uuid.UUID, position entities.Position) error {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if _, err := groupOf(txCtx, ex, organizationID, groupID); err != nil {
			return err
		}
		// The organization's own people, and the people others share with
		// it once it accepted: a group is this organization's to fill.
		n, err := countOfOrganization(txCtx, ex, organizationID, [][16]byte{personID})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: no such person in this organization", apierr.ErrNotFound)
		}
		if err := checkManager(txCtx, ex, organizationID, personID, position.ReportsTo); err != nil {
			return err
		}
		if position.Main {
			if err := clearMainGroup(txCtx, ex, organizationID, personID); err != nil {
				return err
			}
		}
		ins := positionInsert(groupID, personID, position)
		if _, err := ins.Insert(txCtx, ex); err != nil {
			return fmt.Errorf("could not put the person in the group: %w", err)
		}
		return syncUnitSharesOf(txCtx, ex, organizationID, personID)
	})
}

// clearMainGroup makes none of a person's groups in the organization their
// main one, so the one about to be set is the only one.
func clearMainGroup(ctx context.Context, ex runtime.Executor, organizationID, personID uuid.UUID) error {
	groups, err := organizationGroups(ctx, ex, organizationID)
	if err != nil {
		return err
	}
	ids := make([][16]byte, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	var m workflowgroupmembership.Mut
	m.SetMain(false)
	if _, err := workflowgroupmembership.New().Where(
		workflowgroupmembership.WorkflowUserID.Eq(personID),
		workflowgroupmembership.WorkflowGroupID.In(ids...),
		workflowgroupmembership.Main.Eq(true),
	).UpdateAll(ctx, ex, m); err != nil {
		return fmt.Errorf("could not clear the person's main group: %w", err)
	}
	return nil
}

func (r *organizationGroupRepository) RemoveMember(ctx context.Context, organizationID, groupID, personID uuid.UUID) error {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	return r.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		if _, err := groupOf(txCtx, ex, organizationID, groupID); err != nil {
			return err
		}
		if _, err := workflowgroupmembership.New().Where(
			workflowgroupmembership.WorkflowGroupID.Eq(groupID),
			workflowgroupmembership.WorkflowUserID.Eq(personID),
		).DeleteAll(txCtx, ex); err != nil {
			return fmt.Errorf("could not take the person out of the group: %w", err)
		}
		// Leaving a shared unit ends the share it made.
		return syncUnitSharesOf(txCtx, ex, organizationID, personID)
	})
}

// organizationGroups reads every live group of the organization, by name.
func organizationGroups(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID) ([]workflowgroup.Row, error) {
	groups, err := everyRow[workflowgroup.Row](ctx, ex,
		workflowgroup.New().Where(workflowgroup.OrganizationID.Eq(organizationID)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's groups: %w", err)
	}
	slices.SortFunc(groups, func(a, b workflowgroup.Row) int { return strings.Compare(a.Name, b.Name) })
	return groups, nil
}

// groupOf reads one of the organization's groups. A group of another
// organization is not found, the same as one that does not exist.
func groupOf(ctx context.Context, ex runtime.Executor, organizationID, groupID uuid.UUID) (workflowgroup.Row, error) {
	row, found, err := workflowgroup.New().
		Where(workflowgroup.ID.Eq(groupID), workflowgroup.OrganizationID.Eq(organizationID)).
		One(ctx, ex)
	if err != nil {
		return row, fmt.Errorf("could not read the group: %w", err)
	}
	if !found {
		return row, fmt.Errorf("%w: no such group in this organization", apierr.ErrNotFound)
	}
	return row, nil
}

// membershipsOf reads the memberships of groups and the people in them who
// belong to the organization or are shared with it. A membership of somebody
// whose share ended is left out; ending a share deletes it anyway.
func membershipsOf(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, groups []workflowgroup.Row) ([]workflowgroupmembership.Row, map[[16]byte]entities.PersonRef, error) {
	ids := make([][16]byte, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowGroupID.In(ids...)))
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the groups' members: %w", err)
	}
	personIDs := make([][16]byte, 0, len(memberships))
	for _, m := range memberships {
		personIDs = append(personIDs, m.WorkflowUserID)
	}
	shared, err := acceptedShares(ctx, ex, organizationID)
	if err != nil {
		return nil, nil, err
	}
	query := workflowuser.New().
		Where(workflowuser.ID.In(slices.Compact(slices.SortedFunc(slices.Values(personIDs), compareKeys))...)).
		AnyOf(
			workflowuser.And(workflowuser.OrganizationID.Eq(organizationID)),
			workflowuser.And(workflowuser.ID.In(sharedPeople(shared)...)),
		)
	rows, err := everyRow[workflowuser.Row](ctx, ex, query)
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the groups' members: %w", err)
	}
	people := make(map[[16]byte]entities.PersonRef, len(rows))
	for _, p := range rows {
		people[p.ID] = entities.PersonRef{ID: p.ID, Username: p.Username, DisplayName: valueOr(p.DisplayName)}
	}
	return memberships, people, nil
}

// groupFormerNames is the former names of groups, by group.
func groupFormerNames(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, groups []workflowgroup.Row) (map[[16]byte][]string, error) {
	ids := make([][16]byte, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	return formerNamesOf(ctx, ex, organizationID, entities.FormerNameGroup, ids)
}

// organizationGroupFrom shapes a group row with its members and heads.
func organizationGroupFrom(g workflowgroup.Row, memberships []workflowgroupmembership.Row, people map[[16]byte]entities.PersonRef) entities.OrganizationGroup {
	out := entities.OrganizationGroup{
		ID: g.ID, Name: g.Name, Kind: valueOr(g.Kind), Heads: []entities.PersonRef{}, FormerNames: []string{},
	}
	if project, ok := g.ProjectID.Get(); ok {
		id := uuid.UUID(project)
		out.ProjectID = &id
	}
	if parent, ok := g.ParentID.Get(); ok {
		id := uuid.UUID(parent)
		out.ParentID = &id
	}
	for _, m := range memberships {
		person, ok := people[m.WorkflowUserID]
		if m.WorkflowGroupID != g.ID || !ok {
			continue
		}
		out.Members++
		if m.Role == entities.GroupRoleHead {
			out.Heads = append(out.Heads, person)
		}
	}
	slices.SortFunc(out.Heads, func(a, b entities.PersonRef) int { return strings.Compare(a.Username, b.Username) })
	return out
}

// treeOf builds the organization's group tree from its rows.
func treeOf(groups []workflowgroup.Row) *grouptree.Tree {
	nodes := make([]grouptree.Group, 0, len(groups))
	for _, g := range groups {
		node := grouptree.Group{ID: g.ID, Name: g.Name, Kind: valueOr(g.Kind)}
		if parent, ok := g.ParentID.Get(); ok {
			node.Parent = parent
		}
		nodes = append(nodes, node)
	}
	return grouptree.New(nodes)
}

func compareKeys(a, b [16]byte) int {
	return slices.Compare(a[:], b[:])
}

func (r *organizationGroupRepository) People(ctx context.Context, organizationID uuid.UUID, search string, p contracts.Pagination) (contracts.Page[entities.OrganizationPerson], error) {
	empty := contracts.NewPage([]entities.OrganizationPerson{}, 0, p)
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return empty, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return empty, err
	}
	// The organization's own people, and the people other organizations
	// share with it that it accepted.
	shares, err := acceptedShareRows(ctx, ex, organizationID)
	if err != nil {
		return empty, err
	}
	shared := make(map[[16]byte][16]byte, len(shares))
	shareOf := make(map[[16]byte]personshare.Row, len(shares))
	for _, share := range shares {
		shared[share.WorkflowUserID] = share.FromOrganizationID
		shareOf[share.WorkflowUserID] = share
	}
	query := workflowuser.New().Where(workflowuser.OrganizationID.Eq(organizationID))
	if len(shared) > 0 {
		query = workflowuser.New().AnyOf(
			workflowuser.And(workflowuser.OrganizationID.Eq(organizationID)),
			workflowuser.And(workflowuser.ID.In(sharedPeople(shared)...)),
		)
	}
	homes, err := organizationNames(ctx, ex, shared)
	if err != nil {
		return empty, err
	}
	if pattern, ok := containsPattern(search); ok {
		query = query.Any(
			workflowuser.Username.ILike(pattern),
			workflowuser.DisplayName.ILike(pattern),
			workflowuser.Email.ILike(pattern),
		)
	}
	total, err := query.Count(ctx, ex)
	if err != nil {
		return empty, fmt.Errorf("could not count the organization's people: %w", err)
	}
	n := p.Normalize()
	rows, err := query.
		Order(workflowuser.Username.Asc(), workflowuser.ID.Asc()).
		Limit(int64(n.PageSize)).
		Offset(int64(p.Offset())).
		All(ctx, ex, nil)
	if err != nil {
		return empty, fmt.Errorf("could not list the organization's people: %w", err)
	}
	ids := make([][16]byte, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	groups, err := organizationGroups(ctx, ex, organizationID)
	if err != nil {
		return empty, err
	}
	inOrganization := make(map[[16]byte]bool, len(groups))
	for _, g := range groups {
		inOrganization[g.ID] = true
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.In(ids...)))
	if err != nil {
		return empty, fmt.Errorf("could not read the people's groups: %w", err)
	}
	places, err := readPlaces(ctx, ex, organizationID, ids, time.Now())
	if err != nil {
		return empty, err
	}
	// The organization's own former names: a shared person's are their
	// home's.
	formerNames, err := formerNamesOf(ctx, ex, organizationID, entities.FormerNamePerson, ids)
	if err != nil {
		return empty, err
	}
	scopes, err := readOrganizationScopes(ctx, ex, organizationID, ids)
	if err != nil {
		return empty, err
	}
	elsewhere, err := positionsElsewhere(ctx, ex, organizationID, ids, time.Now())
	if err != nil {
		return empty, err
	}
	tree, groupsOf := treeOf(groups), membershipGroups(memberships, inOrganization)
	out := make([]entities.OrganizationPerson, 0, len(rows))
	for _, row := range rows {
		person := entities.OrganizationPerson{
			ID: row.ID, Username: row.Username, DisplayName: valueOr(row.DisplayName), Email: valueOr(row.Email),
			Active: row.Active, Groups: []uuid.UUID{},
			Positions:   emptyIfNil(places.positions[row.ID]),
			Roles:       emptyIfNil(places.roles[row.ID]),
			Projects:    scopes.projectsOf(row.ID, groupsOf[row.ID], tree),
			FormerNames: emptyIfNil(formerNames[row.ID]),
		}
		if main, ok := entities.MainPosition(person.Positions); ok {
			person.ReportsTo = main.ReportsTo
		}
		if from, isShared := shared[row.ID]; isShared {
			// Only who they are crosses: not where their home keeps them,
			// what its systems call them or its values for them. Their
			// values here are the ones this organization keeps on their
			// share.
			person.SharedFrom = &entities.OrganizationRef{ID: from, Name: homes[from]}
			person.Fields = sharedFieldsOf(row.ID, shareOf[row.ID].Fields)
			person.Link = linkOf(shareOf[row.ID])
		} else {
			home := uuid.UUID(row.ProjectID)
			person.ProjectID = &home
			person.ExternalID = valueOr(row.ExternalID)
			person.Fields = participantFrom(row).Fields
			person.Elsewhere = elsewhere[row.ID]
		}
		for _, m := range memberships {
			if m.WorkflowUserID != row.ID || !inOrganization[m.WorkflowGroupID] {
				continue
			}
			person.Groups = append(person.Groups, m.WorkflowGroupID)
			if m.Main {
				main := uuid.UUID(m.WorkflowGroupID)
				person.MainGroup = &main
			}
		}
		out = append(out, person)
	}
	return contracts.NewPage(out, total, p), nil
}

func (r *organizationGroupRepository) EveryPerson(ctx context.Context, organizationID uuid.UUID) ([]entities.WorkflowUser, error) {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return nil, err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().Where(workflowuser.OrganizationID.Eq(organizationID)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's people: %w", err)
	}
	out := make([]entities.WorkflowUser, 0, len(rows))
	for _, row := range rows {
		out = append(out, participantFrom(row))
	}
	return out, nil
}

// DeletePerson removes a person from the organization: from every project
// and every group at once, which is why only the organization can do it.
//
// The row is marked, not destroyed, and keeps its key, so an import naming
// them again reinstates the same person with their history. Their open tasks
// stay where they are, as they do whenever somebody leaves.
func (r *organizationGroupRepository) DeletePerson(ctx context.Context, organizationID, personID uuid.UUID) error {
	if err := r.scope.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	ex, err := r.conn.Executor(ctx)
	if err != nil {
		return err
	}
	n, err := workflowuser.New().Where(workflowuser.ID.Eq(personID), workflowuser.OrganizationID.Eq(organizationID)).Count(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the person: %w", err)
	}
	if n == 0 {
		// Another organization's person is not found, as a person who was
		// never there is.
		return fmt.Errorf("%w: no such person in this organization", apierr.ErrNotFound)
	}
	if err := workflowuser.Delete(ctx, ex, personID); err != nil {
		if errors.Is(err, runtime.ErrNoRow) {
			return fmt.Errorf("%w: no such person in this organization", apierr.ErrNotFound)
		}
		return fmt.Errorf("could not delete the person: %w", err)
	}
	return nil
}

// linkOf is what the receiving organization recorded on a share to find
// the person.
func linkOf(share personshare.Row) *entities.SharedLink {
	link := &entities.SharedLink{
		ExternalID: valueOr(share.ExternalID), Email: valueOr(share.Email),
		LinkedBy: valueOr(share.LinkedBy), LinkedVia: valueOr(share.LinkedVia),
	}
	if at, ok := share.LinkedAt.Get(); ok {
		link.LinkedAt = &at
	}
	return link
}

// positionsElsewhere reads, for the organization's own people, their places
// in the organizations it shares them with and that accepted: that
// organization's id and email for them, and their positions there. Who a
// position reports to stays with that organization.
func positionsElsewhere(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, people [][16]byte, now time.Time) (map[[16]byte][]entities.PositionsElsewhere, error) {
	if len(people) == 0 {
		return nil, nil
	}
	shares, err := everyRow[personshare.Row](ctx, ex, personshare.New().Where(
		personshare.FromOrganizationID.Eq(organizationID),
		personshare.AcceptedAt.IsNotNull(),
		personshare.WorkflowUserID.In(people...),
	))
	if err != nil {
		return nil, fmt.Errorf("could not read where the organization's people are shared: %w", err)
	}
	if len(shares) == 0 {
		return nil, nil
	}
	peopleIn := map[[16]byte][][16]byte{}
	to := make(map[[16]byte][16]byte, len(shares))
	for _, share := range shares {
		peopleIn[share.ToOrganizationID] = append(peopleIn[share.ToOrganizationID], share.WorkflowUserID)
		to[share.ID] = share.ToOrganizationID
	}
	names, err := organizationNames(ctx, ex, to)
	if err != nil {
		return nil, err
	}
	placesIn := make(map[[16]byte]placeOf, len(peopleIn))
	for organization, them := range peopleIn {
		places, err := readPlaces(ctx, ex, organization, them, now)
		if err != nil {
			return nil, err
		}
		placesIn[organization] = places
	}
	out := make(map[[16]byte][]entities.PositionsElsewhere, len(people))
	for _, share := range shares {
		positions := emptyIfNil(placesIn[share.ToOrganizationID].positions[share.WorkflowUserID])
		for i := range positions {
			positions[i].ReportsTo = nil
		}
		out[share.WorkflowUserID] = append(out[share.WorkflowUserID], entities.PositionsElsewhere{
			Organization: entities.OrganizationRef{ID: share.ToOrganizationID, Name: names[share.ToOrganizationID]},
			ExternalID:   valueOr(share.ExternalID),
			Email:        valueOr(share.Email),
			Positions:    positions,
		})
	}
	for person := range out {
		slices.SortFunc(out[person], func(a, b entities.PositionsElsewhere) int {
			return strings.Compare(a.Organization.Name, b.Organization.Name)
		})
	}
	return out, nil
}
