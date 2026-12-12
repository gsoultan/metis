package impl

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
)

// payloadAfterRule is the job payload key naming the rule a waiting task was
// offered by: the job tries the rules after it.
const payloadAfterRule = "after_rule"

// nextRuleOfferer offers a waiting task by the rules after afterRule.
type nextRuleOfferer interface {
	OfferNextRule(ctx context.Context, instanceID uuid.UUID, nodeID, iterationID string, afterRule int) (NextRuleOffer, error)
}

// JobServiceOption configures the job service.
type JobServiceOption func(*jobService)

// WithNextRuleOfferer lets a task nobody took within its step's
// escalate_after be offered by the next rule, by the task service given. A
// task service that cannot offer by rules leaves such jobs doing nothing.
func WithNextRuleOfferer(tasks any) JobServiceOption {
	return func(s *jobService) {
		if offerer, ok := tasks.(nextRuleOfferer); ok {
			s.nextRule = offerer
		}
	}
}

// EnqueueNextRule schedules the offer of a run's task by the rules after
// afterRule, at due, for a step whose rule escalates.
func (s *jobService) EnqueueNextRule(ctx context.Context, instance entities.ProcessInstance, node entities.Node, iterationID string, afterRule int, due time.Time) error {
	job := entities.Job{
		Instance:    &instance,
		Definition:  &entities.ProcessDefinition{ID: instance.Definition.ID},
		Node:        &node,
		IterationID: iterationID,
		Type:        entities.JobOfferNextRule,
		Status:      entities.JobPending,
		Payload:     map[string]any{payloadAfterRule: afterRule},
		MaxRetries:  3,
		NextRunAt:   due,
	}
	if _, err := s.repo.Job().Create(ctx, adapters.JobModelAdapter{Job: job}.ToModel()); err != nil {
		return fmt.Errorf("could not schedule the next rule for step %s: %w", node.ID, err)
	}
	s.wakeWhenDue(ctx, job.NextRunAt)
	return nil
}

// executeOfferNextRule offers the step's task by the next rule, when nobody
// has taken it, and schedules the rule after that when one follows. The job
// completes in the same transaction.
func (s *jobService) executeOfferNextRule(ctx context.Context, job entities.Job) error {
	return s.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		if s.nextRule == nil || job.Instance == nil || job.Node == nil {
			return s.completeJob(txCtx, job)
		}
		after, err := afterRuleOf(job.Payload)
		if err != nil {
			return err
		}
		offer, err := s.nextRule.OfferNextRule(txCtx, job.Instance.ID, job.Node.ID, job.IterationID, after)
		if err != nil {
			return err
		}
		if !offer.NextDue.IsZero() {
			instance := *job.Instance
			if instance.Definition == nil {
				instance.Definition = job.Definition
			}
			if err := s.EnqueueNextRule(txCtx, instance, *job.Node, job.IterationID, offer.RuleNumber, offer.NextDue); err != nil {
				return err
			}
		}
		return s.completeJob(txCtx, job)
	})
}

// afterRuleOf reads the rule number a job's payload names. JSON brings it
// back as a float64.
func afterRuleOf(payload map[string]any) (int, error) {
	switch v := payload[payloadAfterRule].(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	case int64:
		return int(v), nil
	}
	return 0, fmt.Errorf("the job names no rule to go on from: %v", payload[payloadAfterRule])
}
