package impl

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// WithFormerNames lets a process keep reaching people and units by the names
// they had before they were renamed.
func WithFormerNames(names repocontracts.FormerNameRepository) WorkflowUserOption {
	return func(s *workflowUserService) { s.formerNames = names }
}

func (s *workflowUserService) CurrentNames(ctx context.Context, projectID uuid.UUID, kind string, names []string) (map[string]string, error) {
	if s.formerNames == nil || len(names) == 0 {
		return map[string]string{}, nil
	}
	return s.formerNames.CurrentNames(ctx, projectID, kind, names)
}

func (s *workflowUserService) ForgetFormerName(ctx context.Context, organizationID, ownerID uuid.UUID, kind, name string) error {
	if s.formerNames == nil {
		return apierr.Invalidf("this server keeps no former names")
	}
	if organizationID == uuid.Nil || ownerID == uuid.Nil || strings.TrimSpace(name) == "" {
		return apierr.Invalidf("an organization, who had the name and the name are required")
	}
	if err := s.formerNames.Forget(ctx, organizationID, ownerID, kind, name); err != nil {
		return err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("owner_id", ownerID.String()).
		Str("kind", kind).
		Str("name", name).
		Str("changed_by", callerName(ctx)).
		Msg("A former name was forgotten: processes naming it reach nobody now")
	return nil
}

// withCurrentNames is a people match with the names of renamed units and
// people in it replaced by what they are called now: its team, its fallback
// team, the units its group tests name, the usernames it tests for and the
// run's starter. The rule is copied, never changed in place: it is the
// step's, read by every run.
func (s *workflowUserService) withCurrentNames(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.PeopleMatch, entities.MatchRun, error) {
	units, people := namesInMatch(rule)
	if run.StartedBy != "" && !slices.Contains(people, run.StartedBy) {
		people = append(people, run.StartedBy)
	}
	unitNames, err := s.CurrentNames(ctx, projectID, entities.FormerNameGroup, units)
	if err != nil {
		return rule, run, err
	}
	usernames, err := s.CurrentNames(ctx, projectID, entities.FormerNamePerson, people)
	if err != nil {
		return rule, run, err
	}
	if len(unitNames) == 0 && len(usernames) == 0 {
		return rule, run, nil
	}
	if run.StartedBy != "" {
		run.StartedBy = renamedOr(usernames, run.StartedBy)
	}
	rule.Team = renamedOr(unitNames, rule.Team)
	rule.FallbackGroup = renamedOr(unitNames, rule.FallbackGroup)
	rule.Where = renamedConditions(rule.Where, unitNames, usernames)
	rules := make([]entities.MatchRule, len(rule.Rules))
	for i, r := range rule.Rules {
		r.Where = renamedConditions(r.Where, unitNames, usernames)
		rules[i] = r
	}
	if rule.Rules != nil {
		rule.Rules = rules
	}
	return rule, run, nil
}

// namesInMatch is the unit names and usernames a people match names.
func namesInMatch(rule entities.PeopleMatch) (units, people []string) {
	add := func(to []string, names ...string) []string {
		for _, name := range names {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(to, name) {
				to = append(to, name)
			}
		}
		return to
	}
	units = add(units, rule.Team, rule.FallbackGroup)
	conditions := slices.Clone(rule.Where)
	for _, r := range rule.Rules {
		conditions = append(conditions, r.Where...)
	}
	for _, c := range conditions {
		switch {
		case namesUnits(c):
			units = add(units, append([]string{c.Value}, c.Values...)...)
		case namesPeople(c):
			people = add(people, append([]string{c.Value}, c.Values...)...)
		}
	}
	return units, people
}

// namesUnits reports whether a condition's values are unit names. The
// starter's-unit test's value is a kind, not a name.
func namesUnits(c entities.MatchCondition) bool {
	return c.IsGroupTest() && c.Op != entities.MatchHeadOfStarters
}

// namesPeople reports whether a condition's values are usernames: a test of
// who somebody is, or of whom they report to.
func namesPeople(c entities.MatchCondition) bool {
	if c.Field != entities.MatchUsername && c.Field != entities.MatchReportsTo {
		return false
	}
	return c.Op == entities.MatchIs || c.Op == entities.MatchOneOf
}

func renamedConditions(conditions []entities.MatchCondition, units, people map[string]string) []entities.MatchCondition {
	if conditions == nil {
		return nil
	}
	out := make([]entities.MatchCondition, len(conditions))
	for i, c := range conditions {
		names := map[string]string(nil)
		switch {
		case namesUnits(c):
			names = units
		case namesPeople(c):
			names = people
		}
		if names != nil {
			c.Value = renamedOr(names, c.Value)
			values := make([]string, len(c.Values))
			for j, v := range c.Values {
				values[j] = renamedOr(names, v)
			}
			if c.Values != nil {
				c.Values = values
			}
		}
		out[i] = c
	}
	return out
}

// renamedOr is what name is called now, or name when it is nobody's former
// name.
func renamedOr(renamed map[string]string, name string) string {
	if current, ok := renamed[strings.TrimSpace(name)]; ok {
		return current
	}
	return name
}
