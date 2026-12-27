package impl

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
	// A rule written before a unit or a person was renamed names them as
	// they were.
	rule, run, err := s.withCurrentNames(ctx, projectID, rule, run)
	if err != nil {
		return entities.MatchOutcome{}, err
	}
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
			return peoplematch.PersonFacts(person, fields), person.Active
		},
	}
	team, err := s.teamMembers(ctx, projectID, rule.Team)
	if err != nil {
		return entities.MatchOutcome{}, err
	}
	groups := &matchGroups{s: s, projectID: projectID}

	var outcome entities.MatchOutcome
	var everyone []string
	var rulesInWords []string
	for i, r := range rule.RuleList() {
		number := i + 1
		if number <= run.AfterRule {
			continue
		}
		applies, why, _ := peoplematch.Applies(r, fields, facts)
		if !applies {
			outcome.Tried = append(outcome.Tried, entities.RuleTried{Number: number, Name: r.Name, Why: "not for this request: " + why})
			continue
		}
		found, words, nobody, err := s.matchRule(ctx, projectID, rule, r, fields, facts, run, team, groups)
		if lookupErr != nil {
			return entities.MatchOutcome{}, lookupErr
		}
		if err != nil {
			return entities.MatchOutcome{}, err
		}
		if nobody != "" {
			outcome.Tried = append(outcome.Tried, entities.RuleTried{Number: number, Name: r.Name, Why: nobody})
			continue
		}
		if !rule.PicksAll() {
			outcome.Usernames, outcome.Rule = found, words
			outcome.RuleNumber, outcome.RuleName = number, r.Name
			return outcome, nil
		}
		rulesInWords = append(rulesInWords, words)
		for _, username := range found {
			if !slices.Contains(everyone, username) {
				everyone = append(everyone, username)
			}
		}
	}
	if len(everyone) > peoplematch.MaxMatches {
		return nobodyMatched(outcome, rule, tooMany()), nil
	}
	if len(everyone) > 0 {
		slices.Sort(everyone)
		outcome.Usernames, outcome.Rule = everyone, strings.Join(rulesInWords, " | ")
		return outcome, nil
	}
	return nobodyMatched(outcome, rule, whyNobody(outcome.Tried)), nil
}

// matchRule is who one rule offers the task to. nobody says why it offers it
// to nobody; err is a lookup that failed.
func (s *workflowUserService) matchRule(ctx context.Context, projectID uuid.UUID, match entities.PeopleMatch, r entities.MatchRule, fields []entities.PersonField, facts peoplematch.Facts, run entities.MatchRun, team map[string]bool, groups *matchGroups) (found []string, words, nobody string, err error) {
	plan := peoplematch.Resolve(r.Where, fields, facts)
	words = strings.Join(plan.Described, "; ")
	if team != nil {
		words = strings.TrimPrefix(words+"; in "+strings.TrimSpace(match.Team), "; ")
	}
	if plan.Nobody != "" {
		return nil, words, plan.Nobody, nil
	}
	starter := run.StartedBy
	if starter == "" {
		starter = facts.Starter[entities.MatchUsername]
	}
	among, groupWords, nobody, err := groups.among(ctx, match, r.Where, run, starter)
	if len(groupWords) > 0 {
		words = strings.TrimPrefix(words+"; "+strings.Join(groupWords, "; "), "; ")
	}
	if err != nil || nobody != "" {
		return nil, words, nobody, err
	}
	people, err := s.participants.Matching(ctx, projectID, plan.Exact, plan.Username, among, matchReadLimit)
	if err != nil {
		return nil, words, "", err
	}
	if len(people) >= matchReadLimit {
		return nil, words, tooMany(), nil
	}
	now := time.Now()
	away := 0
	for _, person := range people {
		switch {
		case !plan.Admits(person):
		case team != nil && !team[person.Username]:
		case !match.IncludeStarter && person.Username == run.StartedBy:
		case match.ExcludeDeciders && slices.Contains(run.Deciders, person.Username):
		case match.SkipAway && person.AwayAt(now):
			away++
		default:
			found = append(found, person.Username)
		}
	}
	switch {
	case len(found) > peoplematch.MaxMatches:
		return nil, words, tooMany(), nil
	case len(found) == 0 && away > 0:
		return nil, words, fmt.Sprintf("everyone who matches is away (%d)", away), nil
	case len(found) == 0:
		return nil, words, "nobody active in People matches", nil
	}
	slices.Sort(found)
	return found, words, "", nil
}

// teamMembers is the usernames of the team a match is limited to, or nil
// when it is not limited to one. A team with nobody in it is an empty set,
// not nil: the match then finds nobody, rather than everybody.
func (s *workflowUserService) teamMembers(ctx context.Context, projectID uuid.UUID, team string) (map[string]bool, error) {
	team = strings.TrimSpace(team)
	if team == "" {
		return nil, nil
	}
	if s.directory == nil {
		return nil, fmt.Errorf("this server keeps no teams to limit people who match to %s", team)
	}
	members, err := s.directory.MembersOf(ctx, projectID, team)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(members))
	for _, member := range members {
		if member.Active {
			out[member.Username] = true
		}
	}
	return out, nil
}

// whyNobody says why no rule found anybody: the one reason when there was
// one rule, and a count otherwise, with each rule's reason in Tried.
func whyNobody(tried []entities.RuleTried) string {
	switch len(tried) {
	case 0:
		return "the match has no rules"
	case 1:
		return tried[0].Why
	}
	return fmt.Sprintf("none of the %d rules found anybody", len(tried))
}

// PreviewPeopleMatch reads a rule as a run started now by starter would.
func (s *workflowUserService) PreviewPeopleMatch(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, starter string, variables map[string]any) (entities.MatchOutcome, error) {
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return entities.MatchOutcome{}, err
	}
	if err := peoplematch.Validate(rule, fields); err != nil {
		return entities.MatchOutcome{}, apierr.Invalidf("%v", err)
	}
	run := entities.MatchRun{StartedBy: strings.TrimSpace(starter), Variables: variables}
	if run.StartedBy != "" {
		found, ok, err := s.wholeStarterOf(ctx, projectID, run.StartedBy)
		if err != nil {
			return entities.MatchOutcome{}, err
		}
		if !ok {
			return entities.MatchOutcome{}, apierr.Invalidf("%s is not an active person of this project", run.StartedBy)
		}
		run.Starter = found.Variable()
	}
	// The starter was just read from People: read what was read.
	rule.StarterDetails = entities.StarterAtStart
	return s.MatchPeople(ctx, projectID, rule, run)
}

// starterFacts is the starter as the rule reads them: as the run recorded
// them, or as People has them now when the rule says so. A starter no longer
// in People, read now, is nobody.
func (s *workflowUserService) starterFacts(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (map[string]string, error) {
	if !rule.ReadsNow() {
		facts := peoplematch.StarterFacts(run.Starter)
		return s.withRestrictedNow(ctx, projectID, facts)
	}
	starter, found, err := s.wholeStarterOf(ctx, projectID, run.StartedBy)
	if err != nil || !found {
		return nil, err
	}
	return peoplematch.StarterFacts(starter.Variable()), nil
}

// withRestrictedNow adds to a starter as the run recorded them the fields
// only some may read, which a run does not record, as People has them now.
func (s *workflowUserService) withRestrictedNow(ctx context.Context, projectID uuid.UUID, facts map[string]string) (map[string]string, error) {
	if facts == nil {
		return nil, nil
	}
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var restricted []string
	for _, field := range fields {
		if field.Visibility.Restricted() {
			restricted = append(restricted, field.Key)
		}
	}
	if len(restricted) == 0 {
		return facts, nil
	}
	person, err := s.participants.GetByUsername(ctx, projectID, facts[entities.MatchUsername])
	if errors.Is(err, apierr.ErrNotFound) {
		return facts, nil
	}
	if err != nil {
		return nil, err
	}
	for _, key := range restricted {
		if value := person.Fields[key]; value != "" {
			facts[key] = value
		}
	}
	return facts, nil
}

func nobodyMatched(outcome entities.MatchOutcome, rule entities.PeopleMatch, why string) entities.MatchOutcome {
	outcome.Nobody = why
	outcome.FallbackGroup = strings.TrimSpace(rule.FallbackGroup)
	return outcome
}

func tooMany() string {
	return fmt.Sprintf("more than %d people match; the rule is missing a condition", peoplematch.MaxMatches)
}
