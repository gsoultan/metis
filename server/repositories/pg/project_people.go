package pg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/grouptree"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplegroup"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplescope"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroup"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/metis/server/repositories/store/workflowuser"
	"github.com/gsoultan/storm/v2/runtime"
	"github.com/rs/zerolog/log"
)

// The ways a project can say which of its organization's people it can give
// work to.
const (
	scopeEveryone = "everyone"
	scopeGroups   = "groups"
	scopePicked   = "picked"
)

// projectPeople is who one project can give work to, resolved from its
// scope: the one answer every read of a project's people goes through, so a
// list, a lookup by name, a rule and a team's members cannot disagree about
// who is in.
type projectPeople struct {
	project, organization [16]byte
	mode                  string
	// named is everybody the scope lets in by id: the picked list, and in
	// groups mode the people in the chosen groups and in groups inside them.
	named [][16]byte
	// shared is the people other organizations share with this one that it
	// accepted. Their home is another organization, so only reads that give
	// work go through them: see reachable.
	shared [][16]byte
	// sharedFields is the values this organization keeps about each of them
	// under its own fields, from their share. Their home's values never
	// cross.
	sharedFields map[[16]byte]runtime.JSON
}

// resolveProjectPeople reads a project's scope and resolves it.
//
// A project with no scope row is treated as picked with nobody added: it
// sees the people on its own list and no one else in the organization. That
// is what every project was before people were the organization's, and what a
// project made by a replica of the release before is, so a missing row never
// widens what a project sees.
func resolveProjectPeople(ctx context.Context, ex runtime.Executor, projectID uuid.UUID) (projectPeople, error) {
	organization, err := organizationOf(ctx, ex, projectID)
	if err != nil {
		return projectPeople{project: projectID, mode: scopePicked}, err
	}
	scope, err := readScope(ctx, ex, projectID)
	if err != nil {
		return projectPeople{project: projectID, mode: scopePicked}, err
	}
	return resolveScope(ctx, ex, projectID, organization, scope)
}

// readScope reads a project's stored scope: its mode, chosen groups and
// chosen people.
func readScope(ctx context.Context, ex runtime.Executor, projectID uuid.UUID) (entities.PeopleScope, error) {
	scope := entities.PeopleScope{Mode: scopePicked, Groups: []uuid.UUID{}, People: []uuid.UUID{}}
	row, found, err := projectpeoplescope.New().Where(projectpeoplescope.ProjectID.Eq(projectID)).One(ctx, ex)
	if err != nil {
		return scope, fmt.Errorf("could not read who the project can give work to: %w", err)
	}
	if found {
		scope.Mode = row.Mode
	}
	picked, err := everyRow[projectpeoplemember.Row](ctx, ex,
		projectpeoplemember.New().Where(projectpeoplemember.ProjectID.Eq(projectID)))
	if err != nil {
		return scope, fmt.Errorf("could not read the project's people: %w", err)
	}
	for _, m := range picked {
		scope.People = append(scope.People, m.WorkflowUserID)
	}
	chosen, err := everyRow[projectpeoplegroup.Row](ctx, ex,
		projectpeoplegroup.New().Where(projectpeoplegroup.ProjectID.Eq(projectID)))
	if err != nil {
		return scope, fmt.Errorf("could not read the project's groups: %w", err)
	}
	for _, g := range chosen {
		scope.Groups = append(scope.Groups, g.WorkflowGroupID)
	}
	return scope, nil
}

// resolveScope turns a scope, stored or proposed, into who it lets in.
func resolveScope(ctx context.Context, ex runtime.Executor, projectID uuid.UUID, organization [16]byte, scope entities.PeopleScope) (projectPeople, error) {
	p := projectPeople{project: projectID, organization: organization, mode: scope.Mode}
	shares, err := acceptedShareRows(ctx, ex, organization)
	if err != nil {
		return p, err
	}
	p.sharedFields = make(map[[16]byte]runtime.JSON, len(shares))
	for _, share := range shares {
		p.shared = append(p.shared, share.WorkflowUserID)
		p.sharedFields[share.WorkflowUserID] = share.Fields
	}
	switch p.mode {
	case scopeEveryone:
		return p, nil
	case scopePicked, scopeGroups:
		for _, id := range scope.People {
			p.named = append(p.named, id)
		}
		if p.mode != scopeGroups {
			return p, nil
		}
		inGroups, err := p.groupPeople(ctx, ex, scope.Groups)
		p.named = append(p.named, inGroups...)
		return p, err
	default:
		// A mode this release does not know is not guessed at: it lets in
		// nobody, not everybody.
		return p, fmt.Errorf("the project's people scope %q is not one this release knows", p.mode)
	}
}

// groupPeople returns the people in the chosen groups and in the groups
// inside them, as deep as a group tree may go.
func (p *projectPeople) groupPeople(ctx context.Context, ex runtime.Executor, chosen []uuid.UUID) ([][16]byte, error) {
	if len(chosen) == 0 {
		return nil, nil
	}
	roots := make([][16]byte, 0, len(chosen))
	for _, g := range chosen {
		roots = append(roots, g)
	}
	groups, err := workflowgroup.Descend(ctx, ex, roots, grouptree.MaxDepth)
	if err != nil {
		return nil, fmt.Errorf("could not read the groups inside the project's groups: %w", err)
	}
	ids := make([][16]byte, 0, len(groups))
	for _, g := range groups {
		// Descend follows parent_id, which says nothing about whose group it
		// is: only the project's own organization's groups count.
		if org, ok := g.OrganizationID.Get(); ok && org == p.organization {
			ids = append(ids, g.ID)
		}
	}
	memberships, err := everyRow[workflowgroupmembership.Row](ctx, ex,
		workflowgroupmembership.New().Where(workflowgroupmembership.WorkflowGroupID.In(ids...)))
	if err != nil {
		return nil, fmt.Errorf("could not read the members of the project's groups: %w", err)
	}
	people := make([][16]byte, 0, len(memberships))
	for _, m := range memberships {
		people = append(people, m.WorkflowUserID)
	}
	return people, nil
}

// people narrows a read of workflow_users to the people the project can give
// work to.
//
// In picked mode that is the people on the project's list. A person made in
// the project is put on it when they are made, so taking somebody off the list
// takes them out of the project even though they were made there. The one
// exception is a person with no organization yet: a replica of the release
// before writes neither the organization nor the list, and such a person stays
// with the project that holds them until a later migration fills both in. In
// groups and everyone mode, holding a person is not enough: only the scope
// lets them in.
//
// Everything named by id must still be in the project's organization, so a
// list row pointing at another organization's person lets in no one.
func (p projectPeople) people(q workflowuser.Query) workflowuser.Query {
	inOrganization := workflowuser.OrganizationID.Eq(p.organization)
	switch p.mode {
	case scopeEveryone:
		return q.Where(inOrganization)
	case scopeGroups:
		return q.Where(inOrganization, workflowuser.ID.In(p.named...))
	default:
		return q.AnyOf(
			workflowuser.And(workflowuser.ProjectID.Eq(p.project), workflowuser.OrganizationID.IsNull()),
			workflowuser.And(inOrganization, workflowuser.ID.In(p.named...)),
		)
	}
}

// reachable narrows a read of workflow_users to everybody the project can
// give work to: the people of people, and the people other organizations
// share with the project's organization when the scope lets them in. Every
// share is accepted, so nobody arrives here unasked.
//
// A shared person's home is another organization, which alone changes who
// they are: their name, password, fields and absence. So only reads go
// through reachable; a write goes through people, which never finds them.
func (p projectPeople) reachable(q workflowuser.Query) workflowuser.Query {
	if p.mode == scopeEveryone {
		if len(p.shared) == 0 {
			return p.people(q)
		}
		return q.AnyOf(
			workflowuser.And(workflowuser.OrganizationID.Eq(p.organization)),
			workflowuser.And(workflowuser.ID.In(p.shared...)),
		)
	}
	// In picked and groups mode the scope names whom it lets in; of the
	// shared people, only those. Narrowed here so the query stays one test
	// longer, not three.
	sharedNamed := intersectKeys(p.named, p.shared)
	if len(sharedNamed) == 0 {
		return p.people(q)
	}
	inOrganization := workflowuser.And(workflowuser.OrganizationID.Eq(p.organization), workflowuser.ID.In(p.named...))
	if p.mode == scopeGroups {
		return q.AnyOf(inOrganization, workflowuser.And(workflowuser.ID.In(sharedNamed...)))
	}
	return q.AnyOf(
		workflowuser.And(workflowuser.ProjectID.Eq(p.project), workflowuser.OrganizationID.IsNull()),
		inOrganization,
		workflowuser.And(workflowuser.ID.In(sharedNamed...)),
	)
}

// intersectKeys is the keys of a that are also in b.
func intersectKeys(a, b [][16]byte) [][16]byte {
	in := make(map[[16]byte]bool, len(b))
	for _, k := range b {
		in[k] = true
	}
	var out [][16]byte
	for _, k := range a {
		if in[k] {
			out = append(out, k)
			delete(in, k)
		}
	}
	return out
}

// participant shapes a row read through reachable. Of a shared person only
// who they are crosses: not their home's fields, external ID, project or
// password. Their fields are the values this organization keeps about them on
// their share. They are shown as the project's, which is where this read found
// them.
func (p projectPeople) participant(row workflowuser.Row) entities.WorkflowUser {
	person := participantFrom(row)
	if org, ok := row.OrganizationID.Get(); ok && org != p.organization {
		person.Fields = sharedFieldsOf(row.ID, p.sharedFields[row.ID])
		person.ExternalID = ""
		person.HasCredentials = false
		person.Project = &entities.Project{ID: p.project}
	}
	return person
}

// sharedFieldsOf decodes the values an organization keeps about a person
// shared with it. A share that does not decode shows them with none, as
// participantFrom does with a person's own.
func sharedFieldsOf(person [16]byte, raw runtime.JSON) map[string]string {
	fields, err := participantFieldsOf(raw)
	if err != nil {
		log.Warn().Err(err).Str("participant", uuid.UUID(person).String()).Msg("The person fields an organization keeps about a shared person could not be read")
		return nil
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

// wrapIf wraps err with what was being done, and is nil when err is.
func wrapIf(err error, doing string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// keepInProject puts a person on the list of people their project picked, so
// a project keeps the people it makes whatever its scope is later set to. It
// says nothing if they are on it already: an import that runs twice must not
// fail the second time.
func keepInProject(ctx context.Context, ex runtime.Executor, projectID, personID [16]byte) error {
	ins := projectpeoplemember.Create()
	ins.SetProjectID(projectID)
	ins.SetWorkflowUserID(personID)
	ins.DoNothing()
	if _, err := ins.Insert(ctx, ex); err != nil && !errors.Is(err, runtime.ErrConflict) {
		return fmt.Errorf("could not keep the person in their project: %w", err)
	}
	return nil
}
