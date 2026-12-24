package impl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/peoplematch"
)

// matchGroups reads the groups of a project's organization for the group
// tests of one match, once, however many of its rules test groups.
type matchGroups struct {
	s         *workflowUserService
	projectID uuid.UUID
	tree      *peoplematch.GroupTree
}

func (g *matchGroups) load(ctx context.Context) (peoplematch.GroupTree, error) {
	if g.tree != nil {
		return *g.tree, nil
	}
	if g.s.directory == nil {
		return peoplematch.GroupTree{}, errors.New("this server keeps no groups to match people by")
	}
	nodes, err := g.s.directory.GroupTree(ctx, g.projectID)
	if err != nil {
		return peoplematch.GroupTree{}, err
	}
	tree := peoplematch.NewGroupTree(nodes)
	g.tree = &tree
	return tree, nil
}

// among is who a rule's group tests admit: nil when the rule tests no group,
// so that only its field tests narrow the lookup. nobody says why no one can
// be admitted; err is a read that failed.
func (g *matchGroups) among(ctx context.Context, match entities.PeopleMatch, conditions []entities.MatchCondition, run entities.MatchRun, starter string) (among []uuid.UUID, words []string, nobody string, err error) {
	var admitted map[uuid.UUID]bool
	for _, c := range conditions {
		if !c.IsGroupTest() {
			continue
		}
		people, described, why, err := g.admits(ctx, match, c, run, starter)
		if err != nil || why != "" {
			return nil, words, why, err
		}
		words = append(words, described)
		if admitted == nil {
			admitted = people
			continue
		}
		for id := range admitted {
			if !people[id] {
				delete(admitted, id)
			}
		}
	}
	if admitted == nil {
		return nil, words, "", nil
	}
	among = make([]uuid.UUID, 0, len(admitted))
	for id := range admitted {
		among = append(among, id)
	}
	if len(among) == 0 {
		return among, words, "nobody is in every group the rule names", nil
	}
	if len(among) >= matchReadLimit {
		return nil, words, tooMany(), nil
	}
	return among, words, "", nil
}

// admits is the people one group test admits.
func (g *matchGroups) admits(ctx context.Context, match entities.PeopleMatch, c entities.MatchCondition, run entities.MatchRun, starter string) (map[uuid.UUID]bool, string, string, error) {
	tree, err := g.load(ctx)
	if err != nil {
		return nil, "", "", err
	}
	if c.Op == entities.MatchInGroup || c.Op == entities.MatchInOrInside {
		return g.membersOf(ctx, tree, c)
	}
	var target entities.GroupNode
	if c.Op == entities.MatchHeadOfStarters {
		found, why, err := g.startersGroup(ctx, tree, starter, c.Value)
		if err != nil || why != "" {
			return nil, "", why, err
		}
		target = found
	} else {
		found, ok := tree.Named(c.Value)
		if !ok {
			return nil, "", fmt.Sprintf("this project has no group named %s", strings.TrimSpace(c.Value)), nil
		}
		target = found
	}
	return g.heads(ctx, match, c, tree, target, run)
}

// membersOf is the people an "in" test admits: everyone in any group it
// names, and with in_or_inside in the groups inside them.
func (g *matchGroups) membersOf(ctx context.Context, tree peoplematch.GroupTree, c entities.MatchCondition) (map[uuid.UUID]bool, string, string, error) {
	var groups []uuid.UUID
	var names []string
	for _, name := range peoplematch.GroupNames(c) {
		target, ok := tree.Named(name)
		if !ok {
			return nil, "", fmt.Sprintf("this project has no group named %s", name), nil
		}
		names = append(names, target.Name)
		if c.Op == entities.MatchInOrInside {
			groups = append(groups, tree.Inside(target.ID)...)
		} else {
			groups = append(groups, target.ID)
		}
	}
	memberships, err := g.s.directory.MembershipsIn(ctx, groups)
	if err != nil {
		return nil, "", "", err
	}
	people := map[uuid.UUID]bool{}
	for _, m := range memberships {
		people[m.PersonID] = true
	}
	return people, peoplematch.DescribeGroupTest(c, strings.Join(names, " or ")), "", nil
}

// startersGroup is the starter's main group, or the nearest group of kind at
// or above it.
func (g *matchGroups) startersGroup(ctx context.Context, tree peoplematch.GroupTree, starter, kind string) (entities.GroupNode, string, error) {
	if starter == "" {
		return entities.GroupNode{}, "the run records nobody who started it", nil
	}
	person, err := g.s.participants.GetByUsername(ctx, g.projectID, starter)
	if errors.Is(err, apierr.ErrNotFound) {
		return entities.GroupNode{}, fmt.Sprintf("the starter, %s, is not one of this project's people", starter), nil
	}
	if err != nil {
		return entities.GroupNode{}, "", err
	}
	memberships, err := g.s.directory.MembershipsOf(ctx, person.ID)
	if err != nil {
		return entities.GroupNode{}, "", err
	}
	// A membership of a group that is gone is not a group of theirs.
	memberships = slices.DeleteFunc(memberships, func(m entities.GroupMembership) bool {
		_, live := tree.Group(m.GroupID)
		return !live
	})
	main, why := peoplematch.MainGroup(memberships)
	if why != "" {
		return entities.GroupNode{}, "the starter " + why, nil
	}
	found, ok := tree.OfKind(main, kind)
	if !ok {
		start, _ := tree.Group(main)
		return entities.GroupNode{}, fmt.Sprintf("no group of kind %s is at or above the starter's group, %s", strings.TrimSpace(kind), start.Name), nil
	}
	return found, "", nil
}

// heads is the heads of target this project can give the task to. A group
// with none is answered by the group it sits in, and so on up. The starter,
// and whoever already decided when the match asks for somebody new, are
// passed over, so a head's own request goes to the head above them.
func (g *matchGroups) heads(ctx context.Context, match entities.PeopleMatch, c entities.MatchCondition, tree peoplematch.GroupTree, target entities.GroupNode, run entities.MatchRun) (map[uuid.UUID]bool, string, string, error) {
	described := peoplematch.DescribeGroupTest(c, target.Name)
	for _, group := range tree.Up(target.ID) {
		memberships, err := g.s.directory.MembershipsIn(ctx, []uuid.UUID{group.ID})
		if err != nil {
			return nil, "", "", err
		}
		var heads []uuid.UUID
		for _, m := range memberships {
			if m.Head {
				heads = append(heads, m.PersonID)
			}
		}
		if len(heads) == 0 {
			continue
		}
		reachable, err := g.s.participants.Matching(ctx, g.projectID, nil, "", heads, len(heads))
		if err != nil {
			return nil, "", "", err
		}
		people := map[uuid.UUID]bool{}
		for _, person := range reachable {
			switch {
			case !match.IncludeStarter && person.Username == run.StartedBy:
			case match.ExcludeDeciders && slices.Contains(run.Deciders, person.Username):
			default:
				people[person.ID] = true
			}
		}
		if len(people) == 0 {
			continue
		}
		if group.ID != target.ID {
			described += fmt.Sprintf(", answered by the head of %s", group.Name)
		}
		return people, described, "", nil
	}
	return nil, "", fmt.Sprintf("neither %s nor a group above it has a head this project can give work to", target.Name), nil
}
