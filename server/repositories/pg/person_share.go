package pg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/organization"
	"github.com/gsoultan/metis/server/repositories/store/personshare"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
)

type personShareRepository struct {
	conn
}

// NewPersonShareRepository keeps the people one organization shares with
// another.
func NewPersonShareRepository(c *db.Conn) contracts.PersonShareRepository {
	return &personShareRepository{conn: conn{conn: c}}
}

// Share shares one of the organization's own people with another
// organization. The share waits for that organization to accept it.
func (r *personShareRepository) Share(ctx context.Context, from, personID, to uuid.UUID, by string) (entities.PersonShare, error) {
	if err := r.requireOwnOrganization(ctx, from); err != nil {
		return entities.PersonShare{}, err
	}
	if from == to {
		return entities.PersonShare{}, apierr.Invalidf("a person is shared with another organization, not their own")
	}
	var out entities.PersonShare
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		// Only the home organization shares: somebody shared with it is not
		// its to pass on.
		person, found, err := workflowuser.New().
			Where(workflowuser.ID.Eq(personID), workflowuser.OrganizationID.Eq(from)).
			One(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not read the person to share: %w", err)
		}
		if !found {
			return fmt.Errorf("%w: the organization has no such person", apierr.ErrNotFound)
		}
		if _, found, err := organization.New().Where(organization.ID.Eq(to)).One(txCtx, ex); err != nil {
			return fmt.Errorf("could not read the organization to share with: %w", err)
		} else if !found {
			return fmt.Errorf("%w: no organization to share with", apierr.ErrNotFound)
		}
		ins := personshare.Create()
		ins.SetWorkflowUserID(person.ID)
		ins.SetFromOrganizationID(from)
		ins.SetToOrganizationID(to)
		ins.SetSharedBy(by)
		ins.DoNothing()
		row, err := ins.Insert(txCtx, ex)
		if errors.Is(err, runtime.ErrConflict) {
			return apierr.Invalidf("%s is already shared with that organization", person.Username)
		}
		if err != nil {
			return fmt.Errorf("could not share %s: %w", person.Username, err)
		}
		shares, err := sharesFrom(txCtx, ex, []personshare.Row{row})
		if err != nil {
			return err
		}
		out = shares[0]
		return nil
	})
	return out, err
}

// List returns the people the organization shares with others and the
// people others share with it, accepted or not.
func (r *personShareRepository) List(ctx context.Context, organizationID uuid.UUID) (entities.PersonShares, error) {
	out := entities.PersonShares{Outgoing: []entities.PersonShare{}, Incoming: []entities.PersonShare{}}
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return out, err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return out, err
	}
	rows, err := everyRow[personshare.Row](ctx, ex, personshare.New().AnyOf(
		personshare.And(personshare.FromOrganizationID.Eq(organizationID)),
		personshare.And(personshare.ToOrganizationID.Eq(organizationID)),
	))
	if err != nil {
		return out, fmt.Errorf("could not read the organization's shares: %w", err)
	}
	shares, err := sharesFrom(ctx, ex, rows)
	if err != nil {
		return out, err
	}
	for _, share := range shares {
		if share.From.ID == organizationID {
			out.Outgoing = append(out.Outgoing, share)
		} else {
			out.Incoming = append(out.Incoming, share)
		}
	}
	return out, nil
}

// Accept takes a share made with the organization. Accepting one already
// accepted changes nothing.
func (r *personShareRepository) Accept(ctx context.Context, organizationID, shareID uuid.UUID, by string) (entities.PersonShare, error) {
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.PersonShare{}, err
	}
	var out entities.PersonShare
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		row, err := shareTo(txCtx, ex, organizationID, shareID)
		if err != nil {
			return err
		}
		if _, accepted := row.AcceptedAt.Get(); !accepted {
			if err := requireUsernameFree(txCtx, ex, organizationID, row.WorkflowUserID); err != nil {
				return err
			}
			var m personshare.Mut
			m.SetAcceptedBy(by)
			m.SetAcceptedAtNow()
			m.SetUpdatedAtNow()
			if _, err := personshare.New().Where(personshare.ID.Eq(row.ID)).UpdateAll(txCtx, ex, m); err != nil {
				return fmt.Errorf("could not accept the share: %w", err)
			}
			row.AcceptedBy = runtime.Null[string]{V: by, Valid: true}
			row.AcceptedAt = runtime.Null[time.Time]{V: time.Now(), Valid: true}
		}
		shares, err := sharesFrom(txCtx, ex, []personshare.Row{row})
		if err != nil {
			return err
		}
		out = shares[0]
		return nil
	})
	return out, err
}

// requireUsernameFree refuses to accept a person whose username the
// organization already uses, for one of its own people or for somebody
// another organization shares with it. A task names who does it by username,
// so two people of one name would leave it to chance which one is meant.
func requireUsernameFree(ctx context.Context, ex runtime.Executor, organizationID, personID [16]byte) error {
	person, found, err := workflowuser.New().Where(workflowuser.ID.Eq(personID)).One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the shared person: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: the shared person is gone", apierr.ErrNotFound)
	}
	shared, err := acceptedShares(ctx, ex, organizationID)
	if err != nil {
		return err
	}
	taken, err := workflowuser.New().
		Where(workflowuser.Username.Eq(person.Username), workflowuser.ID.NotEq(personID)).
		AnyOf(
			workflowuser.And(workflowuser.OrganizationID.Eq(organizationID)),
			workflowuser.And(workflowuser.ID.In(sharedPeople(shared)...)),
		).
		Exists(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not check the username: %w", err)
	}
	if taken {
		return apierr.Invalidf("the organization already has somebody called %q; rename or merge them before accepting", person.Username)
	}
	return nil
}

// End ends a share from either side. What the receiving organization kept
// about the person goes with it: their memberships of its groups and their
// place on its projects' lists. With apply false it only says so.
func (r *personShareRepository) End(ctx context.Context, organizationID, shareID uuid.UUID, apply bool) (entities.ShareEnding, error) {
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return entities.ShareEnding{}, err
	}
	var out entities.ShareEnding
	err := r.conn.conn.Transact(ctx, func(txCtx context.Context) error {
		ex, err := r.conn.conn.Executor(txCtx)
		if err != nil {
			return err
		}
		row, found, err := personshare.New().
			Where(personshare.ID.Eq(shareID)).
			AnyOf(
				personshare.And(personshare.FromOrganizationID.Eq(organizationID)),
				personshare.And(personshare.ToOrganizationID.Eq(organizationID)),
			).
			ForUpdate().
			One(txCtx, ex)
		if err != nil {
			return fmt.Errorf("could not read the share: %w", err)
		}
		if !found {
			return fmt.Errorf("%w: the organization has no such share", apierr.ErrNotFound)
		}
		shares, err := sharesFrom(txCtx, ex, []personshare.Row{row})
		if err != nil {
			return err
		}
		out.Share = shares[0]
		if out.Share.Unit != nil {
			return apierr.Invalidf("%s is shared through the unit %s: take them out of it, or end the unit's share", out.Share.Person.Username, out.Share.Unit.Name)
		}
		taken, err := takeShareAway(txCtx, ex, row, apply)
		if err != nil {
			return err
		}
		out.Groups, out.Projects, out.Applied = taken.groups, taken.projects, apply
		return nil
	})
	return out, err
}

// takenAway is what ending a share takes, or would take, from the
// organization the person was shared with.
type takenAway struct {
	groups   int
	projects int
}

// takeShareAway ends a share, and with it what the receiving organization
// kept about the person: their memberships of its groups and their place on
// its projects' lists. With apply false it only counts them.
func takeShareAway(ctx context.Context, ex runtime.Executor, row personshare.Row, apply bool) (takenAway, error) {
	var out takenAway
	memberships, picks, err := keptAbout(ctx, ex, row)
	if err != nil {
		return out, err
	}
	if memberships != nil {
		n, err := memberships.Count(ctx, ex)
		if err != nil {
			return out, fmt.Errorf("could not count the person's groups: %w", err)
		}
		out.groups = int(n)
	}
	if picks != nil {
		n, err := picks.Count(ctx, ex)
		if err != nil {
			return out, fmt.Errorf("could not count the person's projects: %w", err)
		}
		out.projects = int(n)
	}
	if !apply {
		return out, nil
	}
	if out.groups > 0 {
		if _, err := memberships.DeleteAll(ctx, ex); err != nil {
			return out, fmt.Errorf("could not take the person out of the organization's groups: %w", err)
		}
	}
	if out.projects > 0 {
		if _, err := picks.DeleteAll(ctx, ex); err != nil {
			return out, fmt.Errorf("could not take the person off the organization's projects: %w", err)
		}
	}
	if _, err := personshare.New().Where(personshare.ID.Eq(row.ID)).DeleteAll(ctx, ex); err != nil {
		return out, fmt.Errorf("could not end the share: %w", err)
	}
	return out, nil
}

// keptAbout is the queries for what the receiving organization of a share
// keeps about the person: their memberships of its groups and their place on
// its projects' lists. Either is nil when it has no groups or no projects.
func keptAbout(ctx context.Context, ex runtime.Executor, row personshare.Row) (*workflowgroupmembership.Query, *projectpeoplemember.Query, error) {
	groups, err := everyRow[workflowgroup.Row](ctx, ex, workflowgroup.New().Where(workflowgroup.OrganizationID.Eq(row.ToOrganizationID)))
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the receiving organization's groups: %w", err)
	}
	projects, err := everyRow[project.Row](ctx, ex, project.New().Where(project.OrganizationID.Eq(row.ToOrganizationID)))
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the receiving organization's projects: %w", err)
	}
	var memberships *workflowgroupmembership.Query
	if len(groups) > 0 {
		groupIDs := make([][16]byte, 0, len(groups))
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}
		q := workflowgroupmembership.New().Where(
			workflowgroupmembership.WorkflowUserID.Eq(row.WorkflowUserID),
			workflowgroupmembership.WorkflowGroupID.In(groupIDs...))
		memberships = &q
	}
	var picks *projectpeoplemember.Query
	if len(projects) > 0 {
		projectIDs := make([][16]byte, 0, len(projects))
		for _, p := range projects {
			projectIDs = append(projectIDs, p.ID)
		}
		q := projectpeoplemember.New().Where(
			projectpeoplemember.WorkflowUserID.Eq(row.WorkflowUserID),
			projectpeoplemember.ProjectID.In(projectIDs...))
		picks = &q
	}
	return memberships, picks, nil
}

// shareTo reads a share made with the organization, locked.
func shareTo(ctx context.Context, ex runtime.Executor, organizationID, shareID uuid.UUID) (personshare.Row, error) {
	row, found, err := personshare.New().
		Where(personshare.ID.Eq(shareID), personshare.ToOrganizationID.Eq(organizationID)).
		ForUpdate().
		One(ctx, ex)
	if err != nil {
		return row, fmt.Errorf("could not read the share: %w", err)
	}
	if !found {
		return row, fmt.Errorf("%w: no share was made with the organization", apierr.ErrNotFound)
	}
	return row, nil
}

// acceptedShares returns the people shared with the organization that it
// accepted, by id, with the organization they come from.
func acceptedShares(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID) (map[[16]byte][16]byte, error) {
	rows, err := acceptedShareRows(ctx, ex, organizationID)
	if err != nil {
		return nil, err
	}
	out := make(map[[16]byte][16]byte, len(rows))
	for _, row := range rows {
		out[row.WorkflowUserID] = row.FromOrganizationID
	}
	return out, nil
}

// acceptedShareRows is the shares to the organization it accepted.
func acceptedShareRows(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID) ([]personshare.Row, error) {
	rows, err := everyRow[personshare.Row](ctx, ex, personshare.New().
		Where(personshare.ToOrganizationID.Eq(organizationID), personshare.AcceptedAt.IsNotNull()))
	if err != nil {
		return nil, fmt.Errorf("could not read the people shared with the organization: %w", err)
	}
	return rows, nil
}

// sharedPeople is the ids of acceptedShares.
func sharedPeople(shared map[[16]byte][16]byte) [][16]byte {
	ids := make([][16]byte, 0, len(shared))
	for id := range shared {
		ids = append(ids, id)
	}
	return ids
}

// countOfOrganization counts the people among ids the organization can put
// in its groups and projects: its own, and the people other organizations
// share with it that it accepted.
func countOfOrganization(ctx context.Context, ex runtime.Executor, organizationID [16]byte, ids [][16]byte) (int, error) {
	shared, err := acceptedShares(ctx, ex, organizationID)
	if err != nil {
		return 0, err
	}
	query := workflowuser.New().Where(workflowuser.ID.In(ids...), workflowuser.OrganizationID.Eq(organizationID))
	if len(shared) > 0 {
		query = workflowuser.New().Where(workflowuser.ID.In(ids...)).AnyOf(
			workflowuser.And(workflowuser.OrganizationID.Eq(organizationID)),
			workflowuser.And(workflowuser.ID.In(sharedPeople(shared)...)),
		)
	}
	n, err := query.Count(ctx, ex)
	if err != nil {
		return 0, fmt.Errorf("could not check the people: %w", err)
	}
	return int(n), nil
}

// sharesFrom reads the people and organizations of share rows. A share of
// somebody since deleted is left out: there is nobody left to share.
func sharesFrom(ctx context.Context, ex runtime.Executor, rows []personshare.Row) ([]entities.PersonShare, error) {
	if len(rows) == 0 {
		return []entities.PersonShare{}, nil
	}
	personIDs := make([][16]byte, 0, len(rows))
	orgIDs := make([][16]byte, 0, 2*len(rows))
	for _, row := range rows {
		personIDs = append(personIDs, row.WorkflowUserID)
		orgIDs = append(orgIDs, row.FromOrganizationID, row.ToOrganizationID)
	}
	people, err := everyRow[workflowuser.Row](ctx, ex, workflowuser.New().Where(workflowuser.ID.In(personIDs...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the shared people: %w", err)
	}
	byPerson := make(map[[16]byte]workflowuser.Row, len(people))
	for _, p := range people {
		byPerson[p.ID] = p
	}
	orgs, err := everyRow[organization.Row](ctx, ex, organization.New().Where(organization.ID.In(orgIDs...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organizations of the shares: %w", err)
	}
	names := make(map[[16]byte]string, len(orgs))
	for _, o := range orgs {
		names[o.ID] = o.Name
	}
	units, err := unitsOfShares(ctx, ex, rows)
	if err != nil {
		return nil, err
	}
	out := make([]entities.PersonShare, 0, len(rows))
	for _, row := range rows {
		person, ok := byPerson[row.WorkflowUserID]
		if !ok {
			continue
		}
		share := entities.PersonShare{
			ID:         row.ID,
			Person:     entities.PersonRef{ID: person.ID, Username: person.Username, DisplayName: valueOr(person.DisplayName)},
			Email:      valueOr(person.Email),
			From:       entities.OrganizationRef{ID: row.FromOrganizationID, Name: names[row.FromOrganizationID]},
			To:         entities.OrganizationRef{ID: row.ToOrganizationID, Name: names[row.ToOrganizationID]},
			SharedBy:   row.SharedBy,
			SharedAt:   row.CreatedAt,
			AcceptedBy: valueOr(row.AcceptedBy),
		}
		if at, ok := row.AcceptedAt.Get(); ok {
			share.AcceptedAt = &at
		}
		if through, ok := row.UnitShareID.Get(); ok {
			if unit, ok := units[through]; ok {
				share.Unit = &unit
			}
		}
		out = append(out, share)
	}
	return out, nil
}

// organizationNames names the organizations people are shared from.
func organizationNames(ctx context.Context, ex runtime.Executor, shared map[[16]byte][16]byte) (map[[16]byte]string, error) {
	if len(shared) == 0 {
		return nil, nil
	}
	ids := make([][16]byte, 0, len(shared))
	for _, from := range shared {
		ids = append(ids, from)
	}
	rows, err := everyRow[organization.Row](ctx, ex, organization.New().Where(organization.ID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the organizations people are shared from: %w", err)
	}
	out := make(map[[16]byte]string, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Name
	}
	return out, nil
}

// Unlink forgets the receiving organization's own id and email for a person
// shared with it, and who linked them. Only the receiving organization can:
// the link is what its import matches on, and nothing of the home's.
func (r *personShareRepository) Unlink(ctx context.Context, organizationID, personID uuid.UUID) error {
	if err := r.requireOwnOrganization(ctx, organizationID); err != nil {
		return err
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return err
	}
	var m personshare.Mut
	m.SetExternalIDNull()
	m.SetEmailNull()
	m.SetLinkedAtNull()
	m.SetLinkedByNull()
	m.SetLinkedViaNull()
	m.SetUpdatedAtNow()
	n, err := personshare.New().Where(
		personshare.WorkflowUserID.Eq(personID),
		personshare.ToOrganizationID.Eq(organizationID),
		personshare.AcceptedAt.IsNotNull(),
	).UpdateAll(ctx, ex, m)
	if err != nil {
		return fmt.Errorf("could not unlink the shared person: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: nobody of that id is shared with the organization", apierr.ErrNotFound)
	}
	return nil
}
