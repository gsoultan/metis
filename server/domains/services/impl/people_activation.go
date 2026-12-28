package impl

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
)

// participantIn reads one of the project's people by id. Somebody in another
// project, or nobody, is not found: the id alone would otherwise let a caller
// who manages one project reach into another's directory.
func (s *peopleSwitchOverService) participantIn(ctx context.Context, projectID, id uuid.UUID) (entities.WorkflowUser, error) {
	if projectID == uuid.Nil {
		return entities.WorkflowUser{}, apierr.Invalidf("a project is required")
	}
	if id == uuid.Nil {
		return entities.WorkflowUser{}, apierr.Invalidf("a participant is required")
	}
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

// HeldTasks lists the project's open tasks the person holds, and the ones
// offered only to them, which nobody could take once they are deactivated.
func (s *peopleSwitchOverService) HeldTasks(ctx context.Context, projectID, participantID uuid.UUID) ([]entities.HeldTask, error) {
	person, err := s.participantIn(ctx, projectID, participantID)
	if err != nil {
		return nil, err
	}
	return s.workOf(ctx, projectID, person.Username)
}

// workOf is what deactivating somebody leaves waiting on them: the tasks they
// hold, then the ones only they could take.
func (s *peopleSwitchOverService) workOf(ctx context.Context, projectID uuid.UUID, username string) ([]entities.HeldTask, error) {
	held, err := s.heldBy(ctx, projectID, username)
	if err != nil {
		return nil, err
	}
	offered, err := s.offeredOnlyTo(ctx, projectID, username)
	if err != nil {
		return nil, err
	}
	return append(held, offered...), nil
}

// offeredOnlyTo lists the open tasks nobody holds that are offered to the
// person and to nobody else who can still take them: every other person and
// group the task names has left, been deactivated or emptied. Those are the
// tasks that would be stranded once the person is not active, whether or not
// they are now, so the list reads the same before and after deactivating.
func (s *peopleSwitchOverService) offeredOnlyTo(ctx context.Context, projectID uuid.UUID, username string) ([]entities.HeldTask, error) {
	rows, err := s.repo.Task().ListOpenByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the project's open tasks: %w", err)
	}
	var offered []entities.Task
	for _, m := range rows {
		t := adapters.TaskEntityAdapter{Model: m}.ToEntity()
		if t.AssigneeUsername() != "" || !namesCandidate(t, username) {
			continue
		}
		offered = append(offered, t)
	}
	if len(offered) == 0 {
		return nil, nil
	}
	dir, err := s.read(ctx, projectID)
	if err != nil {
		return nil, err
	}
	r, err := s.reachFor(ctx, projectID, dir, offered)
	if err != nil {
		return nil, err
	}
	// Judge each task as if the person had gone: an account of the
	// organization by the same name still acts, which reach already says.
	if p, ok := r.people[username]; ok {
		p.Active = false
		people := make(map[string]entities.WorkflowUser, len(r.people))
		for k, v := range r.people {
			people[k] = v
		}
		people[username] = p
		r.people = people
	}
	var out []entities.HeldTask
	for _, t := range offered {
		if _, stranded := r.strand(t); !stranded {
			continue
		}
		h := entities.HeldTask{TaskID: t.ID, Name: t.Name, Since: t.CreatedAt, OfferedOnly: true}
		if t.Instance != nil {
			h.InstanceID = t.Instance.ID
		}
		out = append(out, h)
	}
	return out, nil
}

// namesCandidate says whether the task is offered to username by name.
func namesCandidate(t entities.Task, username string) bool {
	for _, u := range t.CandidateUsers {
		if u != nil && u.Username == username {
			return true
		}
	}
	return false
}

func (s *peopleSwitchOverService) heldBy(ctx context.Context, projectID uuid.UUID, username string) ([]entities.HeldTask, error) {
	rows, err := s.repo.Task().ListOpenByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the project's open tasks: %w", err)
	}
	var held []entities.HeldTask
	for _, m := range rows {
		t := adapters.TaskEntityAdapter{Model: m}.ToEntity()
		if t.AssigneeUsername() != username {
			continue
		}
		h := entities.HeldTask{TaskID: t.ID, Name: t.Name, Since: t.CreatedAt}
		if t.Instance != nil {
			h.InstanceID = t.Instance.ID
		}
		held = append(held, h)
	}
	return held, nil
}

// SetParticipantActive deactivates or reactivates one of the project's people.
//
// Deactivating stops new work reaching them and their People sign-in, and
// keeps the record of what they did. The open tasks they hold are not left
// silently: the caller says what becomes of them, and the result names every
// one still with them, so nothing is stranded without somebody being told.
// Each task is moved as a hand-over by the caller, with their reason, so the
// task's history says who moved it and why; a move the hand-over rules refuse
// leaves that task with the person and says why.
//
// Reactivating moves nothing back: the work went somewhere on purpose.
func (s *peopleSwitchOverService) SetParticipantActive(ctx context.Context, projectID, participantID uuid.UUID, active bool, work entities.HeldWork, actor string) (entities.ActivationResult, error) {
	person, err := s.participantIn(ctx, projectID, participantID)
	if err != nil {
		return entities.ActivationResult{}, err
	}
	if !active {
		if err := checkHeldWork(work); err != nil {
			return entities.ActivationResult{}, err
		}
	}
	if person.Active != active {
		person.Active = active
		if _, err := s.participants.Upsert(ctx, person); err != nil {
			return entities.ActivationResult{}, fmt.Errorf("could not %s %s: %w", map[bool]string{true: "activate", false: "deactivate"}[active], person.Username, err)
		}
	}
	result := entities.ActivationResult{Participant: person}
	if active {
		return result, nil
	}

	held, err := s.workOf(ctx, projectID, person.Username)
	if err != nil {
		return result, err
	}
	result.Moved, result.Kept = s.moveHeld(ctx, held, work, actor)
	return result, nil
}

// moveHeld does with each held task what work says, and returns how many
// moved and the ones still with the person, with why a move was refused.
func (s *peopleSwitchOverService) moveHeld(ctx context.Context, held []entities.HeldTask, work entities.HeldWork, actor string) (int, []entities.KeptTask) {
	moved := 0
	var kept []entities.KeptTask
	for _, h := range held {
		var moveErr error
		if h.OfferedOnly && work.Do != entities.HeldWorkHandOver && work.Do != entities.HeldWorkForward {
			kept = append(kept, entities.KeptTask{HeldTask: h, Why: s.offerOnly(ctx, h, work, actor, &moved)})
			continue
		}
		switch work.Do {
		case entities.HeldWorkHandOver:
			moveErr = s.tasks.AssignTask(ctx, h.TaskID, servicecontracts.HandOver{Actor: actor, Target: work.To, Reason: work.Reason})
		case entities.HeldWorkRelease:
			moveErr = s.tasks.UnclaimTask(ctx, h.TaskID, servicecontracts.HandOver{Actor: actor, Reason: work.Reason})
		case entities.HeldWorkOfferAgain:
			moveErr = s.offerAgain(ctx, h.TaskID, actor, work.Reason)
		case entities.HeldWorkForward:
			moveErr = s.tasks.ForwardTask(ctx, h.TaskID, servicecontracts.Forward{Actor: actor, People: work.People, Units: work.Units, Reason: work.Reason})
		default:
			kept = append(kept, entities.KeptTask{HeldTask: h})
			continue
		}
		if moveErr != nil {
			kept = append(kept, entities.KeptTask{HeldTask: h, Why: moveErr.Error()})
			continue
		}
		moved++
	}
	return moved, kept
}

// offerOnly does what work says with a task offered only to the person, other
// than a hand-over, which moves it the way it moves a held one. It returns why
// the task is still waiting, or "" when it moved, counting the move.
//
// Releasing changes nothing for a task nobody holds, and a step with no rule
// has nobody to offer it to again: both leave it, saying what would move it.
func (s *peopleSwitchOverService) offerOnly(ctx context.Context, h entities.HeldTask, work entities.HeldWork, actor string, moved *int) string {
	const handIt = "nobody else can take it; hand it over to somebody"
	switch work.Do {
	case entities.HeldWorkOfferAgain:
		_, err := s.tasks.RematchTask(ctx, h.TaskID, servicecontracts.HandOver{Actor: actor, Reason: work.Reason})
		if err == nil {
			*moved++
			return ""
		}
		if errors.Is(err, apierr.ErrInvalidArgument) && strings.Contains(err.Error(), "not offered to people who match") {
			return "its step names no rule to offer it again by; " + handIt
		}
		return err.Error()
	case entities.HeldWorkRelease:
		return "it was only offered to them, so releasing it changes nothing; " + handIt
	}
	return ""
}

// ParticipantTeams names the teams one of the project's people is in now.
func (s *peopleSwitchOverService) ParticipantTeams(ctx context.Context, projectID, participantID uuid.UUID) ([]string, error) {
	person, err := s.participantIn(ctx, projectID, participantID)
	if err != nil {
		return nil, err
	}
	names, err := s.participants.GroupNamesOf(ctx, projectID, []uuid.UUID{person.ID})
	if err != nil {
		return nil, fmt.Errorf("read %s's teams: %w", person.Username, err)
	}
	return names[person.ID], nil
}

// MoveTeamWork does what work says with the open tasks a person holds that
// were offered to them through a team they have left: a task offered to one
// of those teams. Their other tasks stay: leaving one team says nothing about
// work that came another way.
func (s *peopleSwitchOverService) MoveTeamWork(ctx context.Context, projectID, participantID uuid.UUID, left []string, work entities.HeldWork, actor string) (entities.TeamWorkResult, error) {
	if err := checkHeldWork(work); err != nil {
		return entities.TeamWorkResult{}, err
	}
	if len(left) == 0 {
		return entities.TeamWorkResult{}, nil
	}
	person, err := s.participantIn(ctx, projectID, participantID)
	if err != nil {
		return entities.TeamWorkResult{}, err
	}
	gone := make(map[string]bool, len(left))
	for _, g := range left {
		gone[strings.ToLower(g)] = true
	}
	rows, err := s.repo.Task().ListOpenByProject(ctx, projectID)
	if err != nil {
		return entities.TeamWorkResult{}, fmt.Errorf("read the project's open tasks: %w", err)
	}
	var held []entities.HeldTask
	for _, m := range rows {
		t := adapters.TaskEntityAdapter{Model: m}.ToEntity()
		if t.AssigneeUsername() != person.Username || !offeredThrough(t, gone) {
			continue
		}
		h := entities.HeldTask{TaskID: t.ID, Name: t.Name, Since: t.CreatedAt}
		if t.Instance != nil {
			h.InstanceID = t.Instance.ID
		}
		held = append(held, h)
	}
	var result entities.TeamWorkResult
	result.Moved, result.Kept = s.moveHeld(ctx, held, work, actor)
	return result, nil
}

// offeredThrough says whether a task was offered to one of the teams named.
func offeredThrough(t entities.Task, teams map[string]bool) bool {
	for _, g := range t.CandidateGroups {
		if g != nil && teams[strings.ToLower(g.Name)] {
			return true
		}
	}
	return false
}

// checkHeldWork refuses a plan for held work that could not be carried out,
// before anybody is deactivated.
func checkHeldWork(work entities.HeldWork) error {
	switch work.Do {
	case "", entities.HeldWorkKeep:
		return nil
	case entities.HeldWorkRelease, entities.HeldWorkHandOver, entities.HeldWorkOfferAgain, entities.HeldWorkForward:
	default:
		return apierr.Invalidf("what to do with their open tasks is keep, release, hand_over, offer_again or forward, not %q", work.Do)
	}
	if strings.TrimSpace(work.Reason) == "" {
		return apierr.Invalidf("moving somebody's open tasks needs a reason: it is kept on each task's history")
	}
	if len([]rune(work.Reason)) > servicecontracts.MaxHandOverReasonLength {
		return apierr.Invalidf("the reason is longer than %d characters", servicecontracts.MaxHandOverReasonLength)
	}
	if work.Do == entities.HeldWorkHandOver && strings.TrimSpace(work.To) == "" {
		return apierr.Invalidf("say who their open tasks go to")
	}
	if work.Do == entities.HeldWorkForward {
		if _, _, err := forwardTargets(servicecontracts.Forward{People: work.People, Units: work.Units, Reason: work.Reason}); err != nil {
			return err
		}
	}
	return nil
}

// offerAgain offers a task to whoever its step's rule finds now, and
// releases one whose step names no rule, so it goes back to whoever the step
// offers it to.
func (s *peopleSwitchOverService) offerAgain(ctx context.Context, taskID uuid.UUID, actor, reason string) error {
	change := servicecontracts.HandOver{Actor: actor, Reason: reason}
	_, err := s.tasks.RematchTask(ctx, taskID, change)
	if err != nil && errors.Is(err, apierr.ErrInvalidArgument) && strings.Contains(err.Error(), "not offered to people who match") {
		return s.tasks.UnclaimTask(ctx, taskID, change)
	}
	return err
}
