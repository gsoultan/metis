package impl

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/adapters"
	"github.com/gsoultan/metis/server/domains/entities"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// personIn is where a person's task work in one project runs: that
// project's organization as the tenant, so every read and write is scoped as
// a User's in that organization is, and the project checked on top of it by
// the actor. uuid.Nil means their home project.
//
// A project other than their home answers only if its scope reaches them
// now: another project of their organization that picked them, or one of an
// organization that accepted them. Any other project is not found, the same
// as one that does not exist.
//
// The organization is read from the project, never from the request. A
// person carries no tenant of their own; one taken from a header would let
// them choose whose tasks they are scoped to.
func (s *taskService) personIn(ctx context.Context, person entities.Person, projectID uuid.UUID) (context.Context, taskActor, error) {
	if person.ID == uuid.Nil || person.ProjectID == uuid.Nil || person.Username == "" {
		return nil, taskActor{}, fmt.Errorf("%w: no person is signed in", apierr.ErrForbidden)
	}
	if projectID == uuid.Nil {
		projectID = person.ProjectID
	}
	system := entities.WithSystemContext(ctx)
	if projectID != person.ProjectID {
		reaches, err := s.repo.PeopleDirectory().Reaches(system, projectID, person.ID)
		if err != nil && !errors.Is(err, apierr.ErrNotFound) {
			return nil, taskActor{}, err
		}
		if !reaches {
			return nil, taskActor{}, fmt.Errorf("%w: no such project", apierr.ErrNotFound)
		}
	}
	project, err := s.repo.Project().Get(system, projectID)
	if err != nil {
		return nil, taskActor{}, fmt.Errorf("read the project of %s: %w", person.Username, err)
	}
	scoped := entities.WithTenantContext(ctx, entities.TenantContext{
		TenantID: uuid.UUID(project.OrganizationID).String(),
	})
	return scoped, s.personActor(person, projectID), nil
}

// personTask is personIn for the project a task is in. A task that does not
// exist and a task in a project that does not reach the person are both not
// found.
func (s *taskService) personTask(ctx context.Context, person entities.Person, id uuid.UUID) (context.Context, taskActor, error) {
	m, err := s.repo.Task().Get(entities.WithSystemContext(ctx), id)
	if err != nil {
		if errors.Is(err, apierr.ErrNotFound) {
			return nil, taskActor{}, fmt.Errorf("%w: no such task", apierr.ErrNotFound)
		}
		return nil, taskActor{}, err
	}
	project := uuid.UUID(m.ProjectID)
	if project == uuid.Nil {
		return nil, taskActor{}, fmt.Errorf("%w: no such task", apierr.ErrNotFound)
	}
	scoped, actor, err := s.personIn(ctx, person, project)
	if errors.Is(err, apierr.ErrNotFound) {
		return nil, taskActor{}, fmt.Errorf("%w: no such task", apierr.ErrNotFound)
	}
	return scoped, actor, err
}

func (s *taskService) ListPersonTasks(ctx context.Context, person entities.Person, projectID uuid.UUID, page repocontracts.Pagination) (repocontracts.Page[entities.Task], error) {
	scoped, actor, err := s.personIn(ctx, person, projectID)
	if err != nil {
		return repocontracts.Page[entities.Task]{}, err
	}
	groups, err := actor.groupKeys(scoped)
	if err != nil {
		return repocontracts.Page[entities.Task]{}, err
	}
	result, err := s.repo.Task().ListOpenForPersonPaged(scoped, actor.project, person.Username, groups, page)
	if err != nil {
		return repocontracts.Page[entities.Task]{}, err
	}
	tasks := make([]entities.Task, len(result.Items))
	for i, m := range result.Items {
		tasks[i] = adapters.TaskEntityAdapter{Model: m}.ToEntity()
	}
	return repocontracts.NewPage(tasks, result.Total, page), nil
}

// ListPersonProjects is every project that gives the person work, with how
// many open tasks each holds for them, so nothing waits where they are not
// looking.
func (s *taskService) ListPersonProjects(ctx context.Context, person entities.Person) ([]entities.PersonProject, error) {
	if person.ID == uuid.Nil || person.ProjectID == uuid.Nil || person.Username == "" {
		return nil, fmt.Errorf("%w: no person is signed in", apierr.ErrForbidden)
	}
	projects, err := s.repo.PeopleDirectory().ProjectsOf(entities.WithSystemContext(ctx), person.ID)
	if err != nil {
		return nil, err
	}
	for i := range projects {
		open, err := s.ListPersonTasks(ctx, person, projects[i].ID, repocontracts.Pagination{Page: 1, PageSize: 1})
		if errors.Is(err, apierr.ErrNotFound) {
			// The scope changed between the two reads: the project no
			// longer gives them work, and shows none.
			continue
		}
		if err != nil {
			return nil, err
		}
		projects[i].Open = int(open.Total)
	}
	return projects, nil
}

// GetPersonTask answers a task that is theirs or offered to them, and "not
// found" for every other one — including one that exists in a project of
// theirs but was given to somebody else. What other people were asked to do
// is not theirs to read.
func (s *taskService) GetPersonTask(ctx context.Context, person entities.Person, id uuid.UUID) (entities.Task, error) {
	task, _, _, err := s.personTaskFor(ctx, person, id)
	return task, err
}

func (s *taskService) personTaskFor(ctx context.Context, person entities.Person, id uuid.UUID) (entities.Task, context.Context, taskActor, error) {
	scoped, actor, err := s.personTask(ctx, person, id)
	if err != nil {
		return entities.Task{}, nil, taskActor{}, err
	}
	m, err := s.repo.Task().Get(scoped, id)
	if err != nil {
		return entities.Task{}, nil, taskActor{}, err
	}
	task := adapters.TaskEntityAdapter{Model: m}.ToEntity()
	if err := actor.reaches(task); err != nil {
		return entities.Task{}, nil, taskActor{}, err
	}
	if task.AssigneeUsername() == person.Username {
		return task, scoped, actor, nil
	}
	if task.Status == entities.TaskUnclaimed && task.AssigneeUsername() == "" {
		if err := s.authorizeCandidateAs(scoped, task, actor); err == nil {
			return task, scoped, actor, nil
		}
	}
	return entities.Task{}, nil, taskActor{}, fmt.Errorf("%w: no such task", apierr.ErrNotFound)
}

// ClaimPersonTask and CompletePersonTask first ask GetPersonTask's question:
// a task the person cannot see is not found, never "forbidden, it is bob's",
// which would tell them it exists and whose it is. The action then checks
// again under its own lock, so a task taken in between is still refused.
func (s *taskService) ClaimPersonTask(ctx context.Context, person entities.Person, id uuid.UUID) error {
	_, scoped, actor, err := s.personTaskFor(ctx, person, id)
	if err != nil {
		return err
	}
	return s.claimAs(scoped, id, actor)
}

func (s *taskService) CompletePersonTask(ctx context.Context, person entities.Person, id uuid.UUID, vars map[string]any) error {
	_, scoped, actor, err := s.personTaskFor(ctx, person, id)
	if err != nil {
		return err
	}
	return s.completeAs(scoped, id, actor, vars)
}

// ReleasePersonTask gives back a task the person took from a pool.
//
// Only their own, and only one that was offered to more than them: a task a
// model gave to them by name has nobody else to go to, and releasing it would
// leave it with nobody at all. Who may move work they do not hold is a User's
// question, on the platform's routes.
func (s *taskService) ReleasePersonTask(ctx context.Context, person entities.Person, id uuid.UUID) error {
	scoped, actor, err := s.personTask(ctx, person, id)
	if err != nil {
		return err
	}
	return s.repo.UnitOfWork().Do(scoped, func(txCtx context.Context) error {
		row, err := s.lockedTask(txCtx, id)
		if err != nil {
			return err
		}
		task := adapters.TaskEntityAdapter{Model: row}.ToEntity()
		if err := actor.reaches(task); err != nil {
			return err
		}
		if task.AssigneeUsername() != person.Username {
			return fmt.Errorf("%w: no such task", apierr.ErrNotFound)
		}
		if err := refuseUnreleasable(task); err != nil {
			return err
		}
		if len(task.CandidateUsers) == 0 && len(task.CandidateGroups) == 0 {
			return apierr.Invalidf("this task was given to you by name; there is nobody to release it to")
		}
		task.Status = entities.TaskUnclaimed
		task.Assignee = nil
		task.Owner, task.DelegationState = nil, ""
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
		}, task, EventTaskUnclaimed, handOverRecord{
			actor:          person.Username,
			previousHolder: person.Username,
			byHolder:       true,
		})
	})
}

// PeopleTasksOf is the People side of the task service: the same rules, the
// same rows and locks, reached as a person.
func PeopleTasksOf(tasks servicecontracts.TaskService) servicecontracts.PeopleTaskService {
	if people, ok := tasks.(servicecontracts.PeopleTaskService); ok {
		return people
	}
	return NewUnavailablePeopleTaskService()
}

// errNoPeopleTasks is what a facade built without the People side answers.
var errNoPeopleTasks = errors.New("people cannot act on tasks: this server was wired without it")

type unavailablePeopleTasks struct{}

// NewUnavailablePeopleTaskService refuses every People task call.
func NewUnavailablePeopleTaskService() servicecontracts.PeopleTaskService {
	return unavailablePeopleTasks{}
}

func (unavailablePeopleTasks) ListPersonTasks(context.Context, entities.Person, uuid.UUID, repocontracts.Pagination) (repocontracts.Page[entities.Task], error) {
	return repocontracts.Page[entities.Task]{}, errNoPeopleTasks
}

func (unavailablePeopleTasks) PersonTaskReasons(context.Context, entities.Person, uuid.UUID, []entities.Task) (map[uuid.UUID]entities.TaskReason, error) {
	return nil, errNoPeopleTasks
}

func (unavailablePeopleTasks) ListPersonProjects(context.Context, entities.Person) ([]entities.PersonProject, error) {
	return nil, errNoPeopleTasks
}

func (unavailablePeopleTasks) GetPersonTask(context.Context, entities.Person, uuid.UUID) (entities.Task, error) {
	return entities.Task{}, errNoPeopleTasks
}

func (unavailablePeopleTasks) ClaimPersonTask(context.Context, entities.Person, uuid.UUID) error {
	return errNoPeopleTasks
}

func (unavailablePeopleTasks) ReleasePersonTask(context.Context, entities.Person, uuid.UUID) error {
	return errNoPeopleTasks
}

func (unavailablePeopleTasks) CompletePersonTask(context.Context, entities.Person, uuid.UUID, map[string]any) error {
	return errNoPeopleTasks
}

func (s *taskService) PersonTaskReasons(ctx context.Context, person entities.Person, projectID uuid.UUID, tasks []entities.Task) (map[uuid.UUID]entities.TaskReason, error) {
	out := make(map[uuid.UUID]entities.TaskReason, len(tasks))
	if len(tasks) == 0 {
		return out, nil
	}
	scoped, actor, err := s.personIn(ctx, person, projectID)
	if err != nil {
		return nil, err
	}
	positions, err := s.repo.PeopleDirectory().PositionsIn(scoped, person.ID, actor.project)
	if err != nil {
		return nil, fmt.Errorf("read the positions of %s: %w", person.Username, err)
	}
	for _, task := range tasks {
		out[task.ID] = taskReason(task, person.Username, positions)
	}
	return out, nil
}

// taskReason is why task is in the inbox of the person named username who
// holds positions: the positions in the units it is offered to, and whether
// it names them.
func taskReason(task entities.Task, username string, positions []entities.TaskPosition) entities.TaskReason {
	var reason entities.TaskReason
	offered := map[string]struct{}{}
	for _, group := range task.CandidateGroups {
		if group == nil {
			continue
		}
		if group.Name != "" {
			offered[group.Name] = struct{}{}
		}
		if group.ID != uuid.Nil {
			offered[group.ID.String()] = struct{}{}
		}
	}
	for _, position := range positions {
		_, byName := offered[position.GroupName]
		_, byID := offered[position.GroupID.String()]
		if byName || byID {
			reason.Positions = append(reason.Positions, position)
		}
	}
	if task.AssigneeUsername() == username && len(reason.Positions) == 0 {
		reason.ByName = true
	}
	for _, candidate := range task.CandidateUsers {
		if candidate != nil && candidate.Username == username {
			reason.ByName = true
		}
	}
	return reason
}
