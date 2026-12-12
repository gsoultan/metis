package impl

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
)

// EventTaskOfferedAgain marks an open task whose step's rule was read again,
// and whose people were replaced by whoever it finds now.
const EventTaskOfferedAgain = "task_offered_again"

// peopleMatchedEvent is the user task handler's timeline entry type for who
// a rule offered a task to; an offer made again writes the same.
const peopleMatchedEvent = "people_matched"

// taskPeopleMatcher is who in a project a rule offers a task to.
type taskPeopleMatcher interface {
	MatchPeople(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.MatchOutcome, error)
}

// TaskServiceOption configures the task service.
type TaskServiceOption func(*taskService)

// WithTaskPeopleMatcher lets an open task be offered again to whoever its
// step's rule finds now.
func WithTaskPeopleMatcher(matcher taskPeopleMatcher) TaskServiceOption {
	return func(s *taskService) { s.matcher = matcher }
}

// RematchTask reads the rule of an open task's step again, against the run
// and People as they are now, and offers the task to whoever it finds. A
// claim is released: whoever held it was chosen by the facts as they were.
//
// It is how work follows a resignation, a promotion or a move between teams,
// and how a task moved onto a rule's step by a migration is offered to
// somebody. Only an administrator, or the task's holder, may do it, with a
// reason unless they hold it.
func (s *taskService) RematchTask(ctx context.Context, id uuid.UUID, change servicecontracts.HandOver) (entities.MatchOutcome, error) {
	if s.matcher == nil {
		return entities.MatchOutcome{}, apierr.Invalidf("this server keeps no People to offer tasks by")
	}
	var outcome entities.MatchOutcome
	err := s.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		row, err := s.lockedTask(txCtx, id)
		if err != nil {
			return err
		}
		task := adapters.TaskEntityAdapter{Model: row}.ToEntity()
		caller := handOverCallerFor(txCtx, change.Actor, task)
		if err := caller.mayRelease(); err != nil {
			return err
		}
		if err := refuseClosed(task, "offered again"); err != nil {
			return err
		}
		if task.AwaitsHandBack() {
			return apierr.Invalidf("this task was delegated to %s by %s; it is handed back, not offered again",
				task.AssigneeUsername(), task.OwnerUsername())
		}
		reason, err := caller.reasonFor(change.Reason, "offering this task again")
		if err != nil {
			return err
		}
		if outcome, _, err = s.matchFor(txCtx, task, 0); err != nil {
			return err
		}

		previous := task.AssigneeUsername()
		task.Status = entities.TaskUnclaimed
		task.Assignee = nil
		task.Owner, task.DelegationState = nil, ""
		task.CandidateUsers = make([]*entities.User, 0, len(outcome.Usernames))
		for _, username := range outcome.Usernames {
			task.CandidateUsers = append(task.CandidateUsers, &entities.User{Username: username})
		}
		task.CandidateGroups = nil
		if outcome.FallbackGroup != "" {
			task.CandidateGroups = []*entities.Group{{Name: outcome.FallbackGroup}}
		}
		if err := s.repo.Task().Update(txCtx, adapters.TaskModelAdapter{Task: task}.ToModel()); err != nil {
			return fmt.Errorf("failed to update task: %w", err)
		}
		if s.auditWriter != nil {
			if err := s.auditWriter.RecordEvent(txCtx, entities.AuditEntry{
				Type: peopleMatchedEvent, Project: task.Project, Instance: task.Instance, Node: namedNode(task),
				Message: offeredAgainMessage(outcome), Timestamp: time.Now(),
				Data: map[string]any{
					"rule": outcome.Rule, "usernames": outcome.Usernames, "fallback_group": outcome.FallbackGroup,
					"nobody": outcome.Nobody, "rule_number": outcome.RuleNumber, "rule_name": outcome.RuleName,
					"tried": outcome.Tried, "again": true,
				},
			}); err != nil {
				return fmt.Errorf("who the task was offered to was not recorded, so it was not offered again: %w", err)
			}
		}
		return s.announceHandOver(txCtx, entities.ProcessEvent{
			Type:      entities.EventTaskUpdated,
			Instance:  task.Instance,
			Project:   task.Project,
			Node:      namedNode(task),
			Timestamp: time.Now().Unix(),
			Variables: task.Variables,
		}, task, EventTaskOfferedAgain, handOverRecord{
			actor:          caller.username,
			previousHolder: previous,
			reason:         reason,
			byHolder:       caller.holdsTask,
		})
	})
	return outcome, err
}

// matchFor reads the rule of the step a task is on against its run now,
// trying only the rules after afterRule. It returns the rule as well.
func (s *taskService) matchFor(ctx context.Context, task entities.Task, afterRule int) (entities.MatchOutcome, entities.PeopleMatch, error) {
	if task.Instance == nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, apierr.Invalidf("this task belongs to no run")
	}
	instanceRow, err := s.repo.Process().Get(ctx, task.Instance.ID)
	if err != nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, err
	}
	instance := adapters.InstanceEntityAdapter{Model: instanceRow}.ToEntity()
	if instance.Definition == nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, fmt.Errorf("run %s names no process version", instance.ID)
	}
	defRow, err := s.repo.Definition().Get(ctx, instance.Definition.ID)
	if err != nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, err
	}
	def := adapters.DefinitionEntityAdapter{Model: defRow}.ToEntity()
	var node *entities.Node
	for _, n := range def.Nodes {
		if n != nil && n.ID == task.NodeID() {
			node = n
		}
	}
	if node == nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, fmt.Errorf("version %d of %s has no step %q", def.Version, def.Key, task.NodeID())
	}
	rule, named, err := entities.PeopleMatchOf(*node)
	if err != nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, err
	}
	if !named {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, apierr.Invalidf("step %s is not offered to people who match a rule, so there is nobody to find again; hand it over instead",
			strings.TrimSpace(node.Name+" ("+node.ID+")"))
	}
	run := entities.MatchRun{
		StartedBy: instance.StartedBy,
		Starter:   instance.Variables[entities.StarterVariable],
		Variables: instance.Variables,
		AfterRule: afterRule,
	}
	if rule.ExcludeDeciders {
		if run.Deciders, err = decidersOf(ctx, s, instance.ID); err != nil {
			return entities.MatchOutcome{}, entities.PeopleMatch{}, err
		}
	}
	projectID := instance.Project
	if projectID == nil {
		projectID = def.Project
	}
	if projectID == nil {
		return entities.MatchOutcome{}, entities.PeopleMatch{}, fmt.Errorf("run %s belongs to no project", instance.ID)
	}
	outcome, err := s.matcher.MatchPeople(ctx, projectID.ID, rule, run)
	return outcome, rule, err
}

func offeredAgainMessage(outcome entities.MatchOutcome) string {
	switch {
	case len(outcome.Usernames) > 0:
		return fmt.Sprintf("Offered again to %s: %s", strings.Join(outcome.Usernames, ", "), outcome.Rule)
	case outcome.FallbackGroup != "":
		return fmt.Sprintf("Offered again, nobody matched (%s), so offered to %s", outcome.Nobody, outcome.FallbackGroup)
	default:
		return fmt.Sprintf("Offered again, nobody matched (%s), so it waits for whoever runs the system", outcome.Nobody)
	}
}
