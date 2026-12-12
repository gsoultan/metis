package impl

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// StepCandidateReader is what answering "who would get this step" reads: the
// instance and its version, its finished tasks for who already decided, and
// People.
type StepCandidateReader interface {
	GetInstance(ctx context.Context, id uuid.UUID) (entities.ProcessInstance, error)
	GetDefinition(ctx context.Context, id uuid.UUID) (*entities.ProcessDefinition, error)
	ListTasksByInstancePaged(ctx context.Context, instanceID uuid.UUID, page repocontracts.Pagination) (repocontracts.Page[entities.Task], error)
	MatchPeople(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.MatchOutcome, error)
}

// assignmentDecisionProperty names the table a step's people come from, as
// the user task handler reads it.
const assignmentDecisionProperty = "assignment_decision_key"

// StepCandidates reads who a user task of a running instance would be
// offered to if the run reached it now. The instance is read as its caller
// may read it, so one outside the caller's organization is not found.
func StepCandidates(ctx context.Context, r StepCandidateReader, instanceID uuid.UUID, stepID string) (entities.StepCandidates, error) {
	instance, err := r.GetInstance(ctx, instanceID)
	if err != nil {
		return entities.StepCandidates{}, err
	}
	if instance.Definition == nil {
		return entities.StepCandidates{}, fmt.Errorf("instance %s names no process version", instanceID)
	}
	def, err := r.GetDefinition(ctx, instance.Definition.ID)
	if err != nil {
		return entities.StepCandidates{}, err
	}
	var node *entities.Node
	for _, n := range def.Nodes {
		if n != nil && n.ID == stepID {
			node = n
			break
		}
	}
	if node == nil {
		return entities.StepCandidates{}, fmt.Errorf("version %d of %s has no step %q: %w", def.Version, def.Key, stepID, apierr.ErrNotFound)
	}
	if node.Type != entities.UserTask && node.Type != entities.ManualTask {
		return entities.StepCandidates{}, apierr.Invalidf("step %q is a %s; only a user task or a manual task is offered to people", stepID, node.Type)
	}
	out := entities.StepCandidates{Step: node.ID, Name: node.Name}

	rule, named, err := entities.PeopleMatchOf(*node)
	if err != nil {
		return out, err
	}
	if named {
		run := entities.MatchRun{
			StartedBy: instance.StartedBy,
			Starter:   instance.Variables[entities.StarterVariable],
			Variables: instance.Variables,
		}
		if rule.ExcludeDeciders {
			if run.Deciders, err = decidersOf(ctx, r, instanceID); err != nil {
				return out, err
			}
		}
		projectID := uuid.Nil
		if def.Project != nil {
			projectID = def.Project.ID
		}
		outcome, err := r.MatchPeople(ctx, projectID, rule, run)
		if err != nil {
			return out, err
		}
		out.Match = &outcome
		return out, nil
	}

	out.DecidedBy = strings.TrimSpace(node.GetStringProperty(assignmentDecisionProperty))
	out.Assignee = strings.Join(namesOf(node.Assignee, instance.Variables), ", ")
	for _, u := range node.CandidateUsers {
		if u != nil {
			out.CandidateUsers = append(out.CandidateUsers, namesOf(u.Username, instance.Variables)...)
		}
	}
	for _, g := range node.CandidateGroups {
		if g != nil {
			out.CandidateGroups = append(out.CandidateGroups, namesOf(g.Name, instance.Variables)...)
		}
	}
	return out, nil
}

// namesOf is who one written name stands for now: itself, or what the lone
// variable it names holds.
func namesOf(written string, vars map[string]any) []string {
	written = strings.TrimSpace(written)
	name, ok := entities.LoneVariable(written)
	if !ok {
		if written == "" {
			return nil
		}
		return []string{written}
	}
	switch v := vars[name].(type) {
	case string:
		var out []string
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
		return out
	case []any:
		var out []string
		for _, item := range v {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
		return out
	}
	return nil
}

// instanceTaskLister reads an instance's tasks a page at a time.
type instanceTaskLister interface {
	ListTasksByInstancePaged(ctx context.Context, instanceID uuid.UUID, page repocontracts.Pagination) (repocontracts.Page[entities.Task], error)
}

// decidersOf are the people who completed a task on the instance so far.
func decidersOf(ctx context.Context, r instanceTaskLister, instanceID uuid.UUID) ([]string, error) {
	var out []string
	for page := 1; page <= 50; page++ {
		tasks, err := r.ListTasksByInstancePaged(ctx, instanceID, repocontracts.Pagination{Page: page, PageSize: 100})
		if err != nil {
			return nil, err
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
