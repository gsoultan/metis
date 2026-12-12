package impl

import (
	"context"
	"fmt"
	"maps"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

// Who started a run.
//
// A run records the username of whoever started it, from their sign-in, and
// keeps them as the People directory had them then — their name, teams and
// person fields — in the starter variable. A step can then send work to "the
// manager in the starter's department", and a decision table can read
// starter.grade.
//
// Neither is ever taken from what a caller sends. A process routes approvals
// by them, so a start form that could say who started it could send its own
// request to whoever it liked. The starter variable is refused from every way
// a caller sets variables: a start, a message, a signal, a task completion,
// an external task's report.

// starterDirectory is what the engine needs of People: the person a username
// names, as a run keeps them.
type starterDirectory interface {
	StarterOf(ctx context.Context, projectID uuid.UUID, username string) (entities.Starter, bool, error)
}

// WithStarterDirectory gives the engine the People directory it reads a run's
// starter from.
func WithStarterDirectory(directory starterDirectory) EngineOption {
	return func(e *Engine) { e.starters = directory }
}

// refuseStarterVariable refuses variables that try to say who started a run.
func refuseStarterVariable(vars map[string]any) error {
	if _, ok := vars[entities.StarterVariable]; ok {
		return apierr.Invalidf("%q is kept by Metis: it is who started the run, taken from their sign-in, and cannot be set; "+
			"name the variable something else", entities.StarterVariable)
	}
	return nil
}

// withStarter returns vars with the starter variable set to the person who
// is starting the run, when People has somebody active by that name. The
// caller's map is not changed.
func (e *Engine) withStarter(ctx context.Context, projectID uuid.UUID, startedBy string, vars map[string]any) (map[string]any, error) {
	if startedBy == "" || e.starters == nil {
		return vars, nil
	}
	starter, found, err := e.starters.StarterOf(ctx, projectID, startedBy)
	if err != nil {
		return nil, fmt.Errorf("could not read who is starting the run from People: %w", err)
	}
	if !found {
		return vars, nil
	}
	out := make(map[string]any, len(vars)+1)
	maps.Copy(out, vars)
	out[entities.StarterVariable] = starter.Variable()
	return out, nil
}

// inheritStarter gives a run another run started its caller's starter: the
// person who asked is still who asked, however many sub-processes the work
// passes through. Whatever the calling step mapped to the name is replaced,
// so a mapping cannot say somebody else started it either.
func (e *Engine) inheritStarter(ctx context.Context, parentInstanceID uuid.UUID, vars map[string]any) (string, map[string]any, error) {
	parent, err := e.repo.Process().Get(ctx, parentInstanceID)
	if err != nil {
		return "", nil, fmt.Errorf("could not read the calling run %s: %w", parentInstanceID, err)
	}
	out := make(map[string]any, len(vars)+1)
	maps.Copy(out, vars)
	delete(out, entities.StarterVariable)
	if starter, ok := parent.Variables[entities.StarterVariable]; ok {
		out[entities.StarterVariable] = starter
	}
	return parent.StartedBy, out, nil
}

// MatchPeople is who in a project a people-match rule offers a task to, read
// from the People directory the engine was given. A migration asks it for a
// task it moves onto a rule's step.
func (e *Engine) MatchPeople(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.MatchOutcome, error) {
	matcher, ok := e.starters.(taskPeopleMatcher)
	if !ok {
		return entities.MatchOutcome{}, apierr.Invalidf("this server keeps no People to offer tasks by")
	}
	return matcher.MatchPeople(ctx, projectID, rule, run)
}
