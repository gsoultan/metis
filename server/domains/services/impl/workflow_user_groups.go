package impl

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

const (
	// maxGroupsPerPerson bounds one request. Somebody in a hundred teams is
	// a directory that wants a different shape, not a longer list.
	maxGroupsPerPerson = 100
	// maxGroupNameLength is the column's width.
	maxGroupNameLength = 255
)

// SetWorkflowUserGroups makes a person's teams exactly the named ones.
//
// A whole list rather than one add or one remove: the person editing sees
// the list, and saving what they see cannot half-apply. Teams named for the
// first time are created, as an import creates them. The change is logged
// with who made it.
func (s *workflowUserService) SetWorkflowUserGroups(ctx context.Context, projectID, id uuid.UUID, groups []string) (entities.GroupsChange, error) {
	if projectID == uuid.Nil {
		return entities.GroupsChange{}, apierr.Invalidf("a project is required")
	}
	if id == uuid.Nil {
		return entities.GroupsChange{}, apierr.Invalidf("a participant is required")
	}
	names, err := cleanGroupNames(groups)
	if err != nil {
		return entities.GroupsChange{}, err
	}
	created, err := s.participants.SetGroups(ctx, projectID, id, names)
	if err != nil {
		return entities.GroupsChange{}, err
	}
	by := ""
	if caller := signedIn(ctx); caller != nil {
		by = caller.Username
	}
	log.Info().
		Str("project_id", projectID.String()).
		Str("participant_id", id.String()).
		Strs("groups", names).
		Int("groups_created", created).
		Str("set_by", by).
		Msg("A person's teams were set")
	return entities.GroupsChange{Groups: names, Created: created}, nil
}

// cleanGroupNames trims, drops repeats and sorts. An empty list is a person
// in no team, which is allowed; an empty name, a name too long for the
// column, or more names than a person sensibly holds are refused.
func cleanGroupNames(groups []string) ([]string, error) {
	if len(groups) > maxGroupsPerPerson {
		return nil, apierr.Invalidf("a person can be in at most %d teams", maxGroupsPerPerson)
	}
	names := make([]string, 0, len(groups))
	for _, raw := range groups {
		name := strings.TrimSpace(raw)
		if name == "" {
			return nil, apierr.Invalidf("a team needs a name")
		}
		if len(name) > maxGroupNameLength || !utf8.ValidString(name) {
			return nil, apierr.Invalidf("the team name %.40q is longer than %d bytes or is not text", name, maxGroupNameLength)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// withGroupNames fills in the teams of each person listed, in one read.
func (s *workflowUserService) withGroupNames(ctx context.Context, projectID uuid.UUID, people []entities.WorkflowUser) error {
	if len(people) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(people))
	for _, p := range people {
		ids = append(ids, p.ID)
	}
	names, err := s.participants.GroupNamesOf(ctx, projectID, ids)
	if err != nil {
		return err
	}
	for i := range people {
		people[i].Groups = names[people[i].ID]
	}
	return nil
}
