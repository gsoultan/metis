package impl

import (
	"bytes"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

// Bounds on what one scope names: far past a real organization's groups, and
// at the size a directory import accepts.
const (
	maxScopeGroups = 500
	maxScopePeople = 10000
)

var errNoPeopleScopes = apierr.Invalidf("this server keeps every project's people to itself")

func (s *workflowUserService) PeopleScope(ctx context.Context, projectID uuid.UUID) (entities.PeopleScope, error) {
	if s.scopes == nil {
		return entities.PeopleScope{}, errNoPeopleScopes
	}
	if projectID == uuid.Nil {
		return entities.PeopleScope{}, apierr.Invalidf("a project is required")
	}
	return s.scopes.Get(ctx, projectID)
}

func (s *workflowUserService) SetPeopleScope(ctx context.Context, projectID uuid.UUID, scope entities.PeopleScope, dryRun bool) (entities.PeopleScopeImpact, error) {
	if s.scopes == nil {
		return entities.PeopleScopeImpact{}, errNoPeopleScopes
	}
	if projectID == uuid.Nil {
		return entities.PeopleScopeImpact{}, apierr.Invalidf("a project is required")
	}
	cleaned, err := cleanPeopleScope(scope)
	if err != nil {
		return entities.PeopleScopeImpact{}, err
	}
	impact, err := s.scopes.Impact(ctx, projectID, cleaned, !dryRun)
	if err != nil || dryRun {
		return impact, err
	}
	by := ""
	if caller := signedIn(ctx); caller != nil {
		by = caller.Username
	}
	log.Info().
		Str("project_id", projectID.String()).
		Str("mode", cleaned.Mode).
		Int("groups", len(cleaned.Groups)).
		Int("people", len(cleaned.People)).
		Int("before", impact.Before).
		Int("after", impact.After).
		Int("left_out", impact.LeftOutCount).
		Int("open_tasks", impact.OpenTasks).
		Str("set_by", by).
		Msg("Who a project can give work to was changed")
	return impact, nil
}

// cleanPeopleScope refuses a mode this release does not know, and sorts and
// de-duplicates what the scope names, so the same choice is always stored
// the same way.
func cleanPeopleScope(scope entities.PeopleScope) (entities.PeopleScope, error) {
	switch scope.Mode {
	case entities.PeopleScopeEveryone, entities.PeopleScopeGroups, entities.PeopleScopePicked:
	default:
		return scope, apierr.Invalidf("mode must be %q, %q (or %q) or %q, not %q",
			entities.PeopleScopeEveryone, entities.PeopleScopeUnits, entities.PeopleScopeGroups, entities.PeopleScopePicked, scope.Mode)
	}
	scope.Groups = uniqueIDs(scope.Groups)
	scope.People = uniqueIDs(scope.People)
	if len(scope.Groups) > maxScopeGroups {
		return scope, apierr.Invalidf("a project can choose at most %d units", maxScopeGroups)
	}
	if len(scope.People) > maxScopePeople {
		return scope, apierr.Invalidf("a project can choose at most %d people by name", maxScopePeople)
	}
	if slices.Contains(scope.Groups, uuid.Nil) || slices.Contains(scope.People, uuid.Nil) {
		return scope, apierr.Invalidf("a chosen group or person has no id")
	}
	return scope, nil
}

// uniqueIDs sorts ids and drops repeats, and is never nil.
func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	out = slices.Compact(out)
	if out == nil {
		out = []uuid.UUID{}
	}
	return out
}
