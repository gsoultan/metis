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

// matchReadLimit is the most people one lookup reads before the conditions
// a query cannot narrow by (a text field, a range of grades) are checked.
// A rule that reaches it is refused as matching too many, as one that ends
// above peoplematch.MaxMatches is.
const matchReadLimit = 5000

// MatchPeople reads a rule against one run and the project's People as they
// are now: active people only, never the starter unless the rule allows it,
// and never someone who already decided on the run when it asks for that.
func (s *workflowUserService) MatchPeople(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.MatchOutcome, error) {
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return entities.MatchOutcome{}, err
	}
	starter, err := s.starterFacts(ctx, projectID, rule, run)
	if err != nil {
		return entities.MatchOutcome{}, err
	}
	var lookupErr error
	facts := peoplematch.Facts{
		Starter:   starter,
		Variables: run.Variables,
		Person: func(username string) (map[string]string, bool) {
			person, err := s.participants.GetByUsername(ctx, projectID, username)
			if err != nil {
				if !errors.Is(err, apierr.ErrNotFound) {
					lookupErr = err
				}
				return nil, false
			}
			return peoplematch.PersonFacts(person), person.Active
		},
	}
	plan := peoplematch.Resolve(rule, fields, facts)
	if lookupErr != nil {
		return entities.MatchOutcome{}, lookupErr
	}
	outcome := entities.MatchOutcome{Rule: strings.Join(plan.Described, "; ")}
	if plan.Nobody != "" {
		return nobodyMatched(outcome, rule, plan.Nobody), nil
	}
	people, err := s.participants.Matching(ctx, projectID, plan.Exact, plan.Username, matchReadLimit)
	if err != nil {
		return entities.MatchOutcome{}, err
	}
	if len(people) >= matchReadLimit {
		return nobodyMatched(outcome, rule, tooMany()), nil
	}
	for _, person := range people {
		switch {
		case !plan.Admits(person):
		case !rule.IncludeStarter && person.Username == run.StartedBy:
		case rule.ExcludeDeciders && slices.Contains(run.Deciders, person.Username):
		default:
			outcome.Usernames = append(outcome.Usernames, person.Username)
		}
	}
	switch {
	case len(outcome.Usernames) > peoplematch.MaxMatches:
		outcome.Usernames = nil
		return nobodyMatched(outcome, rule, tooMany()), nil
	case len(outcome.Usernames) == 0:
		return nobodyMatched(outcome, rule, "nobody active in People matches"), nil
	}
	return outcome, nil
}

// starterFacts is the starter as the rule reads them: as the run recorded
// them, or as People has them now when the rule says so. A starter no longer
// in People, read now, is nobody.
func (s *workflowUserService) starterFacts(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (map[string]string, error) {
	if !rule.ReadsNow() {
		return peoplematch.StarterFacts(run.Starter), nil
	}
	starter, found, err := s.StarterOf(ctx, projectID, run.StartedBy)
	if err != nil || !found {
		return nil, err
	}
	return peoplematch.StarterFacts(starter.Variable()), nil
}

func nobodyMatched(outcome entities.MatchOutcome, rule entities.PeopleMatch, why string) entities.MatchOutcome {
	outcome.Nobody = why
	outcome.FallbackGroup = strings.TrimSpace(rule.FallbackGroup)
	return outcome
}

func tooMany() string {
	return fmt.Sprintf("more than %d people match; the rule is missing a condition", peoplematch.MaxMatches)
}
