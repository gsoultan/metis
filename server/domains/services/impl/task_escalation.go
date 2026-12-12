package impl

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/peoplematch"
	"github.com/gsoultan/metis/server/repositories/models"
)

// NextRuleOffer is what offering a waiting task by the next rule did.
type NextRuleOffer struct {
	// Offered says the task went to the people a later rule found.
	Offered bool
	// RuleNumber is the rule that found them.
	RuleNumber int
	// NextDue is when the task, still unclaimed, goes to the rule after
	// that one. Zero when no rule follows.
	NextDue time.Time
}

// OfferNextRule offers the open task of a run's step to whoever the first
// rule after afterRule finds, when nobody has claimed it yet. A task already
// claimed, completed or withdrawn is left as it is: somebody took it. A task
// no later rule finds anybody for stays with the people it was offered to,
// and the timeline says so.
func (s *taskService) OfferNextRule(ctx context.Context, instanceID uuid.UUID, nodeID, iterationID string, afterRule int) (NextRuleOffer, error) {
	if s.matcher == nil {
		return NextRuleOffer{}, nil
	}
	var offer NextRuleOffer
	err := s.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		id, found, err := s.openTaskAt(txCtx, instanceID, nodeID, iterationID)
		if err != nil || !found {
			return err
		}
		row, err := s.lockedTask(txCtx, id)
		if err != nil {
			return err
		}
		task := adapters.TaskEntityAdapter{Model: row}.ToEntity()
		if task.Status != entities.TaskUnclaimed || task.AssigneeUsername() != "" {
			return nil
		}
		outcome, rule, err := s.matchFor(txCtx, task, afterRule)
		if err != nil {
			return err
		}
		if outcome.RuleNumber == 0 {
			return s.recordEscalation(txCtx, task, outcome, fmt.Sprintf(
				"Nobody took it after %s, and no later rule found anybody (%s), so it stays offered to the same people",
				rule.EscalateAfter, outcome.Nobody))
		}
		task.CandidateUsers = make([]*entities.User, 0, len(outcome.Usernames))
		for _, username := range outcome.Usernames {
			task.CandidateUsers = append(task.CandidateUsers, &entities.User{Username: username})
		}
		task.CandidateGroups = nil
		if err := s.repo.Task().Update(txCtx, adapters.TaskModelAdapter{Task: task}.ToModel()); err != nil {
			return fmt.Errorf("failed to update task: %w", err)
		}
		name := ""
		if outcome.RuleName != "" {
			name = " (" + outcome.RuleName + ")"
		}
		if err := s.recordEscalation(txCtx, task, outcome, fmt.Sprintf(
			"Nobody took it after %s, so offered to %s, chosen by rule %d%s: %s",
			rule.EscalateAfter, strings.Join(outcome.Usernames, ", "), outcome.RuleNumber, name, outcome.Rule)); err != nil {
			return err
		}
		offer = NextRuleOffer{Offered: true, RuleNumber: outcome.RuleNumber}
		if outcome.RuleNumber < len(rule.RuleList()) {
			if offer.NextDue, err = peoplematch.EscalationDue(rule.EscalateAfter, time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
	return offer, err
}

// openTaskAt finds the open task of a run's step, for the iteration named.
func (s *taskService) openTaskAt(ctx context.Context, instanceID uuid.UUID, nodeID, iterationID string) (uuid.UUID, bool, error) {
	rows, err := s.repo.Task().ListByInstance(ctx, instanceID)
	if err != nil {
		return uuid.Nil, false, err
	}
	for _, row := range rows {
		if row.NodeID != nodeID || row.IterationID != iterationID {
			continue
		}
		if row.Status == models.TaskCompleted || row.Status == models.TaskCanceled {
			continue
		}
		return uuid.UUID(row.ID), true, nil
	}
	return uuid.Nil, false, nil
}

func (s *taskService) recordEscalation(ctx context.Context, task entities.Task, outcome entities.MatchOutcome, message string) error {
	if s.auditWriter == nil {
		return nil
	}
	if err := s.auditWriter.RecordEvent(ctx, entities.AuditEntry{
		Type: peopleMatchedEvent, Project: task.Project, Instance: task.Instance, Node: namedNode(task),
		Message: message, Timestamp: time.Now(),
		Data: map[string]any{
			"rule": outcome.Rule, "usernames": outcome.Usernames, "nobody": outcome.Nobody,
			"rule_number": outcome.RuleNumber, "rule_name": outcome.RuleName,
			"tried": outcome.Tried, "escalated": true,
		},
	}); err != nil {
		return fmt.Errorf("who the waiting task went to was not recorded, so it was not moved: %w", err)
	}
	return nil
}
