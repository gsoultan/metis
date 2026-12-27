package pg

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/grouptree"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplegroup"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplemember"
	"github.com/gsoultan/metis/server/repositories/store/projectpeoplescope"
	"github.com/gsoultan/metis/server/repositories/store/workflowgroupmembership"
	"github.com/gsoultan/storm/v2/runtime"
)

// organizationScopes is every project scope of one organization, read once
// for a page of its People list, so the page answers "works in projects" in
// a fixed number of reads however many projects there are.
type organizationScopes struct {
	projects []project.Row
	// mode is each project's scope mode. A project with no row is picked,
	// as resolveProjectPeople treats it: a missing row never widens a scope.
	mode map[[16]byte]string
	// picked is the projects that named each person on their list.
	picked map[[16]byte]map[[16]byte]bool
	// chosen is the groups each project in groups mode chose.
	chosen map[[16]byte]map[[16]byte]bool
}

// readOrganizationScopes reads the scopes of the organization's projects, and
// of the people on the page only the list rows that name them.
func readOrganizationScopes(ctx context.Context, ex runtime.Executor, organizationID uuid.UUID, people [][16]byte) (organizationScopes, error) {
	s := organizationScopes{
		mode:   map[[16]byte]string{},
		picked: map[[16]byte]map[[16]byte]bool{},
		chosen: map[[16]byte]map[[16]byte]bool{},
	}
	projects, err := everyRow[project.Row](ctx, ex, project.New().Where(project.OrganizationID.Eq(organizationID)))
	if err != nil || len(projects) == 0 {
		return s, wrapIf(err, "could not read the organization's projects")
	}
	slices.SortFunc(projects, func(a, b project.Row) int { return strings.Compare(a.Name, b.Name) })
	s.projects = projects
	ids := make([][16]byte, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	if err := s.readModes(ctx, ex, ids); err != nil {
		return s, err
	}
	if err := s.readPicked(ctx, ex, ids, people); err != nil {
		return s, err
	}
	err = s.readChosen(ctx, ex, ids)
	return s, err
}

func (s *organizationScopes) readModes(ctx context.Context, ex runtime.Executor, projects [][16]byte) error {
	rows, err := everyRow[projectpeoplescope.Row](ctx, ex, projectpeoplescope.New().Where(projectpeoplescope.ProjectID.In(projects...)))
	if err != nil {
		return fmt.Errorf("could not read who the projects can give work to: %w", err)
	}
	for _, row := range rows {
		s.mode[row.ProjectID] = row.Mode
	}
	return nil
}

func (s *organizationScopes) readPicked(ctx context.Context, ex runtime.Executor, projects, people [][16]byte) error {
	if len(people) == 0 {
		return nil
	}
	rows, err := everyRow[projectpeoplemember.Row](ctx, ex, projectpeoplemember.New().Where(
		projectpeoplemember.ProjectID.In(projects...), projectpeoplemember.WorkflowUserID.In(people...)))
	if err != nil {
		return fmt.Errorf("could not read the projects' people: %w", err)
	}
	for _, row := range rows {
		addKey(s.picked, row.WorkflowUserID, row.ProjectID)
	}
	return nil
}

func (s *organizationScopes) readChosen(ctx context.Context, ex runtime.Executor, projects [][16]byte) error {
	rows, err := everyRow[projectpeoplegroup.Row](ctx, ex, projectpeoplegroup.New().Where(projectpeoplegroup.ProjectID.In(projects...)))
	if err != nil {
		return fmt.Errorf("could not read the projects' groups: %w", err)
	}
	for _, row := range rows {
		addKey(s.chosen, row.ProjectID, row.WorkflowGroupID)
	}
	return nil
}

// addKey marks value in the set m holds under key.
func addKey(m map[[16]byte]map[[16]byte]bool, key, value [16]byte) {
	if m[key] == nil {
		m[key] = map[[16]byte]bool{}
	}
	m[key][value] = true
}

// projectsOf is the projects that can give the person work, by name, given
// the groups of the organization they are in. It answers as resolveScope
// does: everyone lets in all of the page's people, who are the
// organization's own and those shared with it that it accepted; picked lets
// in the list; groups lets in the list and the people in the chosen groups or
// in groups inside them.
func (s organizationScopes) projectsOf(person [16]byte, groups []uuid.UUID, tree *grouptree.Tree) []entities.ProjectRef {
	out := []entities.ProjectRef{}
	for _, p := range s.projects {
		if s.letsIn(p.ID, person, groups, tree) {
			out = append(out, entities.ProjectRef{ID: p.ID, Name: p.Name})
		}
	}
	return out
}

func (s organizationScopes) letsIn(projectID, person [16]byte, groups []uuid.UUID, tree *grouptree.Tree) bool {
	mode, ok := s.mode[projectID]
	if !ok {
		mode = scopePicked
	}
	switch mode {
	case scopeEveryone:
		return true
	case scopePicked:
		return s.picked[person][projectID]
	case scopeGroups:
		return s.picked[person][projectID] || s.inChosenGroup(projectID, groups, tree)
	default:
		// A mode this release does not know lets in nobody, as resolveScope
		// refuses it.
		return false
	}
}

// inChosenGroup reports whether one of the groups, or a group it sits in, is
// one the project chose.
func (s organizationScopes) inChosenGroup(projectID [16]byte, groups []uuid.UUID, tree *grouptree.Tree) bool {
	chosen := s.chosen[projectID]
	if len(chosen) == 0 {
		return false
	}
	for _, g := range groups {
		for _, up := range tree.Chain(g) {
			if chosen[up] {
				return true
			}
		}
	}
	return false
}

// membershipGroups is the groups of the organization each person is in.
func membershipGroups(memberships []workflowgroupmembership.Row, inOrganization map[[16]byte]bool) map[[16]byte][]uuid.UUID {
	out := map[[16]byte][]uuid.UUID{}
	for _, m := range memberships {
		if inOrganization[m.WorkflowGroupID] {
			out[m.WorkflowUserID] = append(out[m.WorkflowUserID], m.WorkflowGroupID)
		}
	}
	return out
}
