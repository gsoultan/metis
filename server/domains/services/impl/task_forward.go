package impl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/repositories/models"
)

// EventTaskForwarded is the audit type of a task offered to people and units
// an administrator chose, in place of whoever had it.
const EventTaskForwarded = "task_forwarded"

// ForwardTask offers a task to the people and units named, releasing whoever
// held it: the first of them to claim it holds it.
//
// It is how work reaches somebody else when the person it waits for cannot
// act, for one person or several at once, which a hand-over to one account
// cannot do. It changes who the process offered the task to, so only an
// administrator may, always with a reason, and the deviation ledger keeps it.
//
// Deny by default, as a hand-over: every person must be an account of the
// organization or an active person of the project, every unit must have
// somebody who can take work, and nobody whom separation of duties bars from
// the step may be named. One name that fails refuses the whole forward, so a
// task is never offered to fewer people than the caller believes.
func (s *taskService) ForwardTask(ctx context.Context, id uuid.UUID, forward servicecontracts.Forward) error {
	people, units, err := forwardTargets(forward)
	if err != nil {
		return err
	}
	return s.repo.UnitOfWork().Do(ctx, func(txCtx context.Context) error {
		row, err := s.lockedTask(txCtx, id)
		if err != nil {
			return err
		}
		task := adapters.TaskEntityAdapter{Model: row}.ToEntity()
		caller := handOverCallerFor(txCtx, forward.Actor, task)
		if !caller.administrator {
			return apierr.Forbiddenf("only an administrator can forward a task to other people")
		}
		if err := refuseClosed(task, "forwarded"); err != nil {
			return err
		}
		if task.AwaitsHandBack() {
			return apierr.Invalidf("this task was delegated to %s by %s; it has to be handed back to %s before it can be forwarded",
				task.AssigneeUsername(), task.OwnerUsername(), task.OwnerUsername())
		}
		reason := strings.TrimSpace(forward.Reason)
		if reason == "" {
			return apierr.Invalidf("say why you are forwarding this task: the reason is kept on its history")
		}
		if err := s.admitForward(txCtx, row, people, units); err != nil {
			return err
		}

		previous := task.AssigneeUsername()
		task.Status = entities.TaskUnclaimed
		task.Assignee = nil
		task.Owner, task.DelegationState = nil, ""
		task.CandidateUsers = make([]*entities.User, 0, len(people))
		for _, p := range people {
			task.CandidateUsers = append(task.CandidateUsers, &entities.User{Username: p})
		}
		task.CandidateGroups = make([]*entities.Group, 0, len(units))
		for _, u := range units {
			task.CandidateGroups = append(task.CandidateGroups, &entities.Group{Name: u})
		}
		if err := s.repo.Task().Update(txCtx, adapters.TaskModelAdapter{Task: task}.ToModel()); err != nil {
			return fmt.Errorf("failed to update task: %w", err)
		}
		return s.announceHandOver(txCtx, entities.ProcessEvent{
			Type:      entities.EventTaskUpdated,
			Instance:  task.Instance,
			Project:   task.Project,
			Node:      namedNode(task),
			Timestamp: time.Now().Unix(),
			Variables: task.Variables,
		}, task, EventTaskForwarded, handOverRecord{
			actor:          caller.username,
			previousHolder: previous,
			target:         forwardedTo(people, units),
			reason:         reason,
			byHolder:       caller.holdsTask,
			forwarded:      &forwardedOffer{people: people, units: units},
		})
	})
}

// forwardTargets trims, de-duplicates and bounds who a forward names, and
// refuses one that names nobody or carries too long a reason.
func forwardTargets(forward servicecontracts.Forward) (people, units []string, err error) {
	people = cleanNames(forward.People)
	units = cleanNames(forward.Units)
	if len(people)+len(units) == 0 {
		return nil, nil, apierr.Invalidf("say who the task is forwarded to: at least one person or unit")
	}
	if len(people)+len(units) > servicecontracts.MaxForwardTargets {
		return nil, nil, apierr.Invalidf("a task can be forwarded to at most %d people and units together; forward it to a unit instead",
			servicecontracts.MaxForwardTargets)
	}
	if utf8.RuneCountInString(forward.Reason) > servicecontracts.MaxHandOverReasonLength {
		return nil, nil, apierr.Invalidf("the reason is longer than %d characters; say it more briefly", servicecontracts.MaxHandOverReasonLength)
	}
	return people, units, nil
}

// cleanNames trims names and drops empty and repeated ones, keeping order.
func cleanNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// admitForward refuses a forward to anybody who could not take the task.
func (s *taskService) admitForward(ctx context.Context, row models.TaskModel, people, units []string) error {
	node, err := s.nodeBehind(ctx, row)
	if err != nil {
		return fmt.Errorf("read the step the task belongs to: %w", err)
	}
	if node == nil {
		return apierr.Invalidf("this task's step is no longer part of its process, so nobody can check who may do it; " +
			"it cannot be forwarded")
	}
	projectID := uuid.UUID(row.ProjectID)
	project, err := s.repo.Project().Get(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read the project the task belongs to: %w", err)
	}
	org := uuid.UUID(project.OrganizationID)
	for _, p := range people {
		if err := s.canTakeWork(ctx, projectID, org, p); err != nil {
			return err
		}
		other, conflict, err := s.conflictingStepOn(ctx, row, node, p)
		if err != nil {
			return err
		}
		if conflict {
			return apierr.Invalidf("%s already did %q on this case, and the same person may not also do %q; leave them out",
				p, stepName(other), row.Name)
		}
	}
	for _, u := range units {
		if err := s.unitCanTakeWork(ctx, projectID, org, u); err != nil {
			return err
		}
	}
	return nil
}

// canTakeWork refuses a name that is neither an account of the organization
// nor an active person of the project. Both are told the same thing, so the
// answer reveals nothing about other organizations' usernames.
func (s *taskService) canTakeWork(ctx context.Context, projectID, org uuid.UUID, username string) error {
	nobody := apierr.Invalidf("there is nobody called %q in this project who can take work", username)
	account, err := s.repo.User().GetByUsername(ctx, username)
	switch {
	case err == nil && belongsTo(account, org):
		return nil
	case err != nil && !errors.Is(err, apierr.ErrNotFound):
		return fmt.Errorf("look up %s: %w", username, err)
	}
	person, err := s.repo.PeopleDirectory().Named(ctx, projectID, username)
	if errors.Is(err, apierr.ErrNotFound) {
		return nobody
	}
	if err != nil {
		return fmt.Errorf("look up %s: %w", username, err)
	}
	if !person.Active {
		return apierr.Invalidf("%s is deactivated and cannot take work", username)
	}
	return nil
}

// unitCanTakeWork refuses a unit nobody in it could take the task from: one
// that does not exist, or whose members have all left or been deactivated.
func (s *taskService) unitCanTakeWork(ctx context.Context, projectID, org uuid.UUID, unit string) error {
	groups, err := s.repo.Group().List(ctx, org)
	if err != nil {
		return fmt.Errorf("read the organization's groups: %w", err)
	}
	for _, g := range groups {
		if g.Name != unit {
			continue
		}
		members, err := s.repo.Group().ListGroupMembers(ctx, uuid.UUID(g.ID))
		if err != nil {
			return fmt.Errorf("read the members of %s: %w", unit, err)
		}
		if len(members) > 0 {
			return nil
		}
	}
	members, err := s.repo.PeopleDirectory().MembersOf(ctx, projectID, unit)
	if err != nil {
		return fmt.Errorf("read the members of %s: %w", unit, err)
	}
	for _, m := range members {
		if m.Active {
			return nil
		}
	}
	return apierr.Invalidf("nobody in %q can take the task: there is no such unit in this project, or everybody in it has left", unit)
}

// forwardedOffer is who a forward offered the task to.
type forwardedOffer struct {
	people []string
	units  []string
}

// forwardedTo names who a task was forwarded to, as the trail says it.
func forwardedTo(people, units []string) string {
	names := slices.Clone(people)
	for _, u := range units {
		names = append(names, "unit "+u)
	}
	return strings.Join(names, ", ")
}
