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

// Bounds on a reporting chain: how far up or down it is followed, and how
// many reports below one person are listed.
const (
	maxChainLevels  = 20
	maxChainReports = 1000
	// defaultChainField is the field followed when the caller names none.
	defaultChainField = "reports_to"
)

// chainField checks that key names a person field of the project, or the
// built-in reports_to: the field a chain is followed by. It returns the
// project's fields, for reading each person's value of it.
func (s *workflowUserService) chainField(ctx context.Context, projectID uuid.UUID, key string) (string, []entities.PersonField, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		key = defaultChainField
	}
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return "", nil, err
	}
	for _, f := range fields {
		if f.Key == key {
			if f.Kind != entities.PersonFieldPerson {
				return "", nil, apierr.Invalidf("%s is a %s field; a chain follows a field that names a person, such as reports_to", key, f.Kind)
			}
			return key, fields, nil
		}
	}
	if key == entities.MatchReportsTo {
		// Who each person reports to in their main position.
		return key, fields, nil
	}
	return "", nil, apierr.Invalidf("this project has no person field %q to follow; define one that names a person, such as reports_to", key)
}

// chainValue is whom a person's chain field names: their own field, or for
// the built-in reports_to the manager of their main position.
func chainValue(p entities.WorkflowUser, key string, fields []entities.PersonField) string {
	return peoplematch.PersonFacts(p, fields)[key]
}

// personByID reads one of the project's people by id.
func (s *workflowUserService) personByID(ctx context.Context, projectID, id uuid.UUID) (entities.WorkflowUser, error) {
	people, err := s.participants.ListByProject(ctx, projectID, 0)
	if err != nil {
		return entities.WorkflowUser{}, err
	}
	for _, p := range people {
		if p.ID == id {
			return p, nil
		}
	}
	return entities.WorkflowUser{}, fmt.Errorf("%w: no such participant in this project", apierr.ErrNotFound)
}

// ManagersOf follows field up from one of the project's people: their
// manager, their manager's manager, and so on to the top.
func (s *workflowUserService) ManagersOf(ctx context.Context, projectID, id uuid.UUID, field string) (entities.PeopleChain, error) {
	key, fields, err := s.chainField(ctx, projectID, field)
	if err != nil {
		return entities.PeopleChain{}, err
	}
	person, err := s.personByID(ctx, projectID, id)
	if err != nil {
		return entities.PeopleChain{}, err
	}
	chain := entities.PeopleChain{Field: key, People: []entities.ChainPerson{}}
	seen := []string{strings.ToLower(person.Username)}
	next := chainValue(person, key, fields)
	for level := 1; next != ""; level++ {
		if level > maxChainLevels {
			chain.Ends = fmt.Sprintf("stopped after %d levels", maxChainLevels)
			break
		}
		if slices.Contains(seen, strings.ToLower(next)) {
			chain.Ends = fmt.Sprintf("%s comes back to %s", key, next)
			break
		}
		manager, err := s.participants.GetByUsername(ctx, projectID, next)
		if errors.Is(err, apierr.ErrNotFound) {
			chain.Ends = fmt.Sprintf("%s names %s, who is not in People", key, next)
			break
		}
		if err != nil {
			return entities.PeopleChain{}, err
		}
		chain.People = append(chain.People, chainPerson(manager, level))
		seen = append(seen, strings.ToLower(manager.Username))
		next = chainValue(manager, key, fields)
	}
	return chain, nil
}

// ReportsOf lists the people whose field names one of the project's people,
// and with depth above 1 theirs too, down to depth levels. Depth 0 is every
// level.
func (s *workflowUserService) ReportsOf(ctx context.Context, projectID, id uuid.UUID, field string, depth int) (entities.PeopleChain, error) {
	key, fields, err := s.chainField(ctx, projectID, field)
	if err != nil {
		return entities.PeopleChain{}, err
	}
	if depth < 0 || depth > maxChainLevels {
		return entities.PeopleChain{}, apierr.Invalidf("depth is from 1 to %d, or 0 for every level", maxChainLevels)
	}
	if depth == 0 {
		depth = maxChainLevels
	}
	person, err := s.personByID(ctx, projectID, id)
	if err != nil {
		return entities.PeopleChain{}, err
	}
	people, err := s.participants.ListByProject(ctx, projectID, 0)
	if err != nil {
		return entities.PeopleChain{}, err
	}
	below := map[string][]entities.WorkflowUser{}
	for _, p := range people {
		if manager := strings.ToLower(chainValue(p, key, fields)); manager != "" {
			below[manager] = append(below[manager], p)
		}
	}
	chain := entities.PeopleChain{Field: key, People: []entities.ChainPerson{}}
	seen := map[string]bool{strings.ToLower(person.Username): true}
	level := []string{strings.ToLower(person.Username)}
	for n := 1; n <= depth && len(level) > 0; n++ {
		var next []string
		var found []entities.ChainPerson
		for _, username := range level {
			for _, report := range below[username] {
				name := strings.ToLower(report.Username)
				if seen[name] {
					continue
				}
				seen[name] = true
				found = append(found, chainPerson(report, n))
				next = append(next, name)
			}
		}
		slices.SortFunc(found, func(a, b entities.ChainPerson) int { return strings.Compare(a.Username, b.Username) })
		chain.People = append(chain.People, found...)
		if len(chain.People) > maxChainReports {
			chain.People = chain.People[:maxChainReports]
			chain.Ends = fmt.Sprintf("listed the first %d", maxChainReports)
			return chain, nil
		}
		level = next
	}
	if len(level) > 0 && depth == maxChainLevels {
		for _, username := range level {
			if len(below[username]) > 0 {
				chain.Ends = fmt.Sprintf("stopped after %d levels", maxChainLevels)
				break
			}
		}
	}
	return chain, nil
}

func chainPerson(p entities.WorkflowUser, level int) entities.ChainPerson {
	return entities.ChainPerson{Username: p.Username, DisplayName: p.DisplayName, Level: level, Active: p.Active}
}
