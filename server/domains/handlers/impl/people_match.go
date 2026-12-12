package impl

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/peoplematch"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// PeopleMatcher is who in a project a people-match rule offers a task to.
type PeopleMatcher interface {
	MatchPeople(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.MatchOutcome, error)
}

// EventPeopleMatched is the timeline entry saying who a rule offered a task to.
const EventPeopleMatched = "people_matched"

// maxDeciderPages bounds the read of a run's earlier tasks, at 100 a page.
const maxDeciderPages = 50

// matchPeople offers the task to the people who match the node's rule, when
// it names one, in place of whoever else the diagram or a table named.
//
// Nobody matching is not an error that stops the run: the task goes to the
// rule's fallback team, or names nobody and so falls to the people who run
// the system, as any task naming nobody does. The timeline says which, and
// why. A rule that cannot be read, or a directory that cannot be, is an
// error: guessing who may approve is worse than not making the task.
func (h *UserTaskHandler) matchPeople(ctx context.Context, instance *entities.ProcessInstance, def *entities.ProcessDefinition, node entities.Node) (entities.Node, escalation, error) {
	rule, named, err := entities.PeopleMatchOf(node)
	if err != nil || !named {
		return node, escalation{}, err
	}
	if h.peopleMatcher == nil {
		return node, escalation{}, fmt.Errorf("step %s is offered to people who match a rule, and this server keeps no People to match", node.ID)
	}
	run := entities.MatchRun{
		StartedBy: instance.StartedBy,
		Starter:   instance.Variables[entities.StarterVariable],
		Variables: instance.Variables,
	}
	if rule.ExcludeDeciders {
		if run.Deciders, err = h.deciders(ctx, instance.ID); err != nil {
			return node, escalation{}, err
		}
	}
	outcome, err := h.peopleMatcher.MatchPeople(ctx, projectOf(def), rule, run)
	if err != nil {
		return node, escalation{}, fmt.Errorf("step %s: could not find the people who match: %w", node.ID, err)
	}

	node.Assignee = ""
	node.CandidateUsers = make([]*entities.User, 0, len(outcome.Usernames))
	for _, username := range outcome.Usernames {
		node.CandidateUsers = append(node.CandidateUsers, &entities.User{Username: username})
	}
	node.CandidateGroups = nil
	if outcome.FallbackGroup != "" {
		node.CandidateGroups = []*entities.Group{{Name: outcome.FallbackGroup}}
	}
	h.recordMatch(ctx, instance, node, outcome)
	return node, escalationOf(rule, outcome), nil
}

// NextRuleScheduler schedules the offer of a run's task by the rules after
// afterRule, at due.
type NextRuleScheduler interface {
	EnqueueNextRule(ctx context.Context, instance entities.ProcessInstance, node entities.Node, iterationID string, afterRule int, due time.Time) error
}

// escalation is when a task offered by one rule goes to the next: after is
// the rule that offered it, zero when it does not escalate.
type escalation struct {
	after int
	due   time.Time
}

// escalationOf is the escalation of a task offered by outcome: none unless
// the match escalates, a rule chose the people, and a rule follows it.
func escalationOf(rule entities.PeopleMatch, outcome entities.MatchOutcome) escalation {
	if strings.TrimSpace(rule.EscalateAfter) == "" || rule.PicksAll() || outcome.RuleNumber == 0 || outcome.RuleNumber >= len(rule.RuleList()) {
		return escalation{}
	}
	due, err := peoplematch.EscalationDue(rule.EscalateAfter, time.Now())
	if err != nil {
		// Validate refused this at deploy; a rule that reached here anyway
		// waits rather than stopping the run.
		log.Warn().Err(err).Msg("A people match's escalate_after could not be read; the task waits")
		return escalation{}
	}
	return escalation{after: outcome.RuleNumber, due: due}
}

func (h *UserTaskHandler) scheduleEscalation(ctx context.Context, instance *entities.ProcessInstance, node entities.Node, iterationID string, e escalation) error {
	if e.after == 0 || h.escalations == nil {
		return nil
	}
	return h.escalations.EnqueueNextRule(ctx, *instance, node, iterationID, e.after, e.due)
}

// deciders are the people who completed a task on the run so far.
func (h *UserTaskHandler) deciders(ctx context.Context, instanceID uuid.UUID) ([]string, error) {
	var out []string
	for page := 1; page <= maxDeciderPages; page++ {
		tasks, err := h.taskService.ListTasksByInstancePaged(ctx, instanceID, repocontracts.Pagination{Page: page, PageSize: 100})
		if err != nil {
			return nil, fmt.Errorf("could not read who already decided on the run: %w", err)
		}
		for _, task := range tasks.Items {
			who := task.AssigneeUsername()
			if task.Status == entities.TaskCompleted && who != "" && !slices.Contains(out, who) {
				out = append(out, who)
			}
		}
		if int64(page*100) >= tasks.Total || len(tasks.Items) == 0 {
			break
		}
	}
	return out, nil
}

// recordMatch puts who the rule offered the task to on the timeline.
func (h *UserTaskHandler) recordMatch(ctx context.Context, instance *entities.ProcessInstance, node entities.Node, outcome entities.MatchOutcome) {
	if h.auditWriter == nil {
		return
	}
	nodeCopy := node
	entry := entities.AuditEntry{
		Instance:  &entities.ProcessInstance{ID: instance.ID},
		Node:      &nodeCopy,
		Type:      EventPeopleMatched,
		Message:   describeMatch(outcome),
		Timestamp: time.Now(),
		Data: map[string]any{
			"rule":           outcome.Rule,
			"usernames":      outcome.Usernames,
			"fallback_group": outcome.FallbackGroup,
			"nobody":         outcome.Nobody,
			"rule_number":    outcome.RuleNumber,
			"rule_name":      outcome.RuleName,
			"tried":          outcome.Tried,
		},
	}
	if instance.Project != nil {
		entry.Project = &entities.Project{ID: instance.Project.ID}
	}
	if err := h.auditWriter.RecordEvent(ctx, entry); err != nil {
		log.Error().Err(err).Msg("Could not record who a task was offered to; the offer stands")
	}
}

func describeMatch(outcome entities.MatchOutcome) string {
	switch {
	case len(outcome.Usernames) > 0 && outcome.RuleNumber > 0 && (outcome.RuleNumber > 1 || len(outcome.Tried) > 0 || outcome.RuleName != ""):
		return fmt.Sprintf("Offered to %s, chosen by rule %d%s: %s", strings.Join(outcome.Usernames, ", "), outcome.RuleNumber, ruleNameSuffix(outcome.RuleName), outcome.Rule)
	case len(outcome.Usernames) > 0:
		return fmt.Sprintf("Offered to %s: %s", strings.Join(outcome.Usernames, ", "), outcome.Rule)
	case outcome.FallbackGroup != "":
		return fmt.Sprintf("Nobody matched (%s), so offered to %s", outcome.Nobody, outcome.FallbackGroup)
	default:
		return fmt.Sprintf("Nobody matched (%s), so it waits for whoever runs the system", outcome.Nobody)
	}
}

func ruleNameSuffix(name string) string {
	if name == "" {
		return ""
	}
	return " (" + name + ")"
}
