package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

type peopleDirectoryRepository struct {
	conn *db.Conn
}

// NewPeopleDirectoryRepository reads the People directory from the main
// database, where it is, whichever environment a task is in. Removed people
// are not found: the soft delete is compiled into every read.
func NewPeopleDirectoryRepository(conn *db.Conn) contracts.PeopleDirectoryRepository {
	return &peopleDirectoryRepository{conn: conn}
}

func (r *peopleDirectoryRepository) GroupsOf(ctx context.Context, participantID, projectID uuid.UUID) ([]entities.WorkflowGroup, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.Eq(participantID)))
	if err != nil {
		return nil, fmt.Errorf("could not read the groups of participant %s: %w", participantID, err)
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
	rows, err := everyRow[workflowgroup.Row](ctx, ex, nameable)
	if err != nil {
		return nil, fmt.Errorf("could not read the groups of participant %s: %w", participantID, err)
	}
	groups := make([]entities.WorkflowGroup, 0, len(rows))
	for _, row := range rows {
		groups = append(groups, groupFrom(row))
	}
	return groups, nil
}

func (r *peopleDirectoryRepository) Reaches(ctx context.Context, projectID, personID uuid.UUID) (bool, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return false, err
	}
	return projectReaches(ctx, ex, projectID, personID)
}

// ProjectsOf reads the person's organization and the organizations that
// accepted them, then asks each of their projects' scopes. A project's scope
// is the one answer to who it reaches, so this cannot list a project that
// would refuse the person's task.
func (r *peopleDirectoryRepository) ProjectsOf(ctx context.Context, personID uuid.UUID) ([]entities.PersonProject, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	person, found, err := workflowuser.New().Where(workflowuser.ID.Eq(personID)).One(ctx, ex)
	if err != nil {
		return nil, fmt.Errorf("could not read the person: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("%w: no such person", apierr.ErrNotFound)
	}
	home, found, err := project.New().Where(project.ID.Eq(person.ProjectID)).One(ctx, ex)
	if err != nil {
		return nil, fmt.Errorf("could not read the person's project: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("%w: the person's project is gone", apierr.ErrNotFound)
	}
	orgIDs := [][16]byte{home.OrganizationID}
	shares, err := everyRow[personshare.Row](ctx, ex, personshare.New().
		Where(personshare.WorkflowUserID.Eq(personID), personshare.AcceptedAt.IsNotNull()))
	if err != nil {
		return nil, fmt.Errorf("could not read the person's shares: %w", err)
	}
	// Each organization's mail goes where it recorded, else to their own
	// address, as the task links it sends them do.
	own := valueOr(person.Email)
	addresses := map[[16]byte]string{home.OrganizationID: own}
	for _, s := range shares {
		orgIDs = append(orgIDs, s.ToOrganizationID)
		addresses[s.ToOrganizationID] = own
		if email, ok := s.Email.Get(); ok && strings.TrimSpace(email) != "" {
			addresses[s.ToOrganizationID] = email
		}
	}
	orgs, err := everyRow[organization.Row](ctx, ex, organization.New().Where(organization.ID.In(orgIDs...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the person's organizations: %w", err)
	}
	orgNames := make(map[[16]byte]string, len(orgs))
	for _, o := range orgs {
		orgNames[o.ID] = o.Name
	}
	projects, err := everyRow[project.Row](ctx, ex, project.New().Where(project.OrganizationID.In(orgIDs...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organizations' projects: %w", err)
	}
	slices.SortFunc(projects, func(a, b project.Row) int {
		if c := strings.Compare(orgNames[a.OrganizationID], orgNames[b.OrganizationID]); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	out := []entities.PersonProject{{
		ID: home.ID, Name: home.Name, Home: true,
		Organization: entities.OrganizationRef{ID: home.OrganizationID, Name: orgNames[home.OrganizationID]},
		Email:        addresses[home.OrganizationID],
	}}
	for _, p := range projects {
		if p.ID == home.ID {
			continue
		}
		reaches, err := projectReaches(ctx, ex, p.ID, personID)
		if err != nil {
			return nil, err
		}
		if reaches {
			out = append(out, entities.PersonProject{
				ID: p.ID, Name: p.Name,
				Organization: entities.OrganizationRef{ID: p.OrganizationID, Name: orgNames[p.OrganizationID]},
				Email:        addresses[p.OrganizationID],
			})
		}
	}
	return out, nil
}

func (r *peopleDirectoryRepository) Named(ctx context.Context, projectID uuid.UUID, username string) (entities.WorkflowUser, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	people, err := resolveProjectPeople(ctx, ex, projectID)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	// The project's own person of the name comes first: accepting a share
	// refuses a name the organization uses, but a later import can still
	// bring in one of its own under it.
	row, found, err := people.people(workflowuser.New()).
		Where(workflowuser.Username.Eq(username)).
		One(ctx, ex)
	if err == nil && !found {
		row, found, err = people.reachable(workflowuser.New()).
			Where(workflowuser.Username.Eq(username)).
			One(ctx, ex)
	}
	if err != nil {
		return entities.WorkflowUser{}, fmt.Errorf("could not read participant %q: %w", username, err)
	}
	if !found {
		return entities.WorkflowUser{}, fmt.Errorf("%w: no participant %q in this project", apierr.ErrNotFound, username)
	}
	return people.participant(row), nil
}

func (r *peopleDirectoryRepository) Participant(ctx context.Context, id uuid.UUID) (entities.WorkflowUser, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	row, found, err := workflowuser.New().Where(workflowuser.ID.Eq(id)).One(ctx, ex)
	if err != nil {
		return entities.WorkflowUser{}, fmt.Errorf("could not read participant %s: %w", id, err)
	}
	if !found {
		return entities.WorkflowUser{}, fmt.Errorf("%w: no participant %s", apierr.ErrNotFound, id)
	}
	return participantFrom(row), nil
}

// MembersOf matches the group by name or id, as a task's candidate group is
// matched, among the groups the project can name: its own and its
// organization's. Another project's group of the same name is somebody
// else's.
func (r *peopleDirectoryRepository) MembersOf(ctx context.Context, projectID uuid.UUID, group string) ([]entities.WorkflowUser, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	inProject, err := projectGroups(ctx, ex, projectID, workflowgroup.New())
	if err != nil {
		return nil, err
	}
	q := inProject.Where(workflowgroup.Name.Eq(group))
	if id, parseErr := uuid.Parse(group); parseErr == nil {
		q = inProject.Where(workflowgroup.ID.Eq(id))
	}
	groups, err := everyRow[workflowgroup.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not read group %q: %w", group, err)
	}
	if len(groups) == 0 {
		return nil, nil
	}
	ids := make([][16]byte, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowGroupID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the members of group %q: %w", group, err)
	}
	memberships = onlyHeld(memberships, time.Now())
	if len(memberships) == 0 {
		return nil, nil
	}
	people := make([][16]byte, 0, len(memberships))
	for _, m := range memberships {
		people = append(people, m.WorkflowUserID)
	}
	rows, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().Where(workflowuser.ID.In(people...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the members of group %q: %w", group, err)
	}
	members := make([]entities.WorkflowUser, 0, len(rows))
	for _, row := range rows {
		members = append(members, participantFrom(row))
	}
	return members, nil
}

// GroupTree reads every live group of the project's organization: the
// nesting is the organization's, so a team made in another project still
// sits inside the organization's department. Only the groups the project can
// name are marked Nameable.
func (r *peopleDirectoryRepository) GroupTree(ctx context.Context, projectID uuid.UUID) ([]entities.GroupNode, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return nil, err
	}
	rows, err := everyRow[workflowgroup.Row](ctx, ex, workflowgroup.New().AnyOf(
		workflowgroup.And(workflowgroup.OrganizationID.Eq(organization)),
		workflowgroup.And(workflowgroup.ProjectID.Eq(projectID)),
	))
	if err != nil {
		return nil, fmt.Errorf("could not read the organization's groups: %w", err)
	}
	out := make([]entities.GroupNode, 0, len(rows))
	for _, row := range rows {
		node := entities.GroupNode{ID: row.ID, Name: row.Name, Kind: valueOr(row.Kind)}
		if parent, ok := row.ParentID.Get(); ok {
			id := uuid.UUID(parent)
			node.ParentID = &id
		}
		project, inProject := row.ProjectID.Get()
		org, inOrg := row.OrganizationID.Get()
		node.Nameable = (inProject && uuid.UUID(project) == projectID) || (!inProject && inOrg && uuid.UUID(org) == organization)
		out = append(out, node)
	}
	return out, nil
}

func (r *peopleDirectoryRepository) MembershipsIn(ctx context.Context, groups []uuid.UUID) ([]entities.GroupMembership, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	ids := make([][16]byte, 0, len(groups))
	for _, id := range groups {
		ids = append(ids, id)
	}
	return r.memberships(ctx, workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowGroupID.In(ids...)))
}

func (r *peopleDirectoryRepository) MembershipsOf(ctx context.Context, personID uuid.UUID) ([]entities.GroupMembership, error) {
	return r.memberships(ctx, workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowUserID.Eq(personID)))
}

func (r *peopleDirectoryRepository) memberships(ctx context.Context, q workflowgroupmembership.Query) ([]entities.GroupMembership, error) {
	ex, err := r.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := everyRow[workflowgroupmembership.Row](ctx, ex, q)
	if err != nil {
		return nil, fmt.Errorf("could not read group memberships: %w", err)
	}
	rows = onlyHeld(rows, time.Now())
	out := make([]entities.GroupMembership, 0, len(rows))
	for _, row := range rows {
		out = append(out, entities.GroupMembership{
			GroupID: row.WorkflowGroupID, PersonID: row.WorkflowUserID,
			Head: row.Role == entities.GroupRoleHead, Main: row.Main,
		})
	}
	return out, nil
}
