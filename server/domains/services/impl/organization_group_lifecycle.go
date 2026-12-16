package impl

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

// maxGroupDescriptionLength bounds what a description can hold: enough to say
// what the group is for, not a document.
const maxGroupDescriptionLength = 2000

func (s *workflowUserService) CreateOrganizationGroup(ctx context.Context, organizationID uuid.UUID, group entities.NewGroup) (entities.OrganizationGroup, error) {
	if s.groups == nil {
		return entities.OrganizationGroup{}, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil {
		return entities.OrganizationGroup{}, apierr.Invalidf("an organization is required")
	}
	cleaned, err := cleanNewGroup(group)
	if err != nil {
		return entities.OrganizationGroup{}, err
	}
	created, err := s.groups.Create(ctx, organizationID, cleaned)
	if err != nil {
		return created, err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("group_id", created.ID.String()).
		Str("name", created.Name).
		Str("changed_by", callerName(ctx)).
		Msg("A group was made for the organization")
	return created, nil
}

func (s *workflowUserService) DeleteOrganizationGroup(ctx context.Context, organizationID, groupID uuid.UUID) error {
	if s.groups == nil {
		return errNoOrganizationGroups
	}
	if organizationID == uuid.Nil || groupID == uuid.Nil {
		return apierr.Invalidf("an organization and a group are required")
	}
	if err := s.groups.Delete(ctx, organizationID, groupID); err != nil {
		return err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("group_id", groupID.String()).
		Str("changed_by", callerName(ctx)).
		Msg("A group of the organization was deleted")
	return nil
}

// cleanNewGroup trims a new group and checks it is one a process can name.
func cleanNewGroup(group entities.NewGroup) (entities.NewGroup, error) {
	group.Name = strings.TrimSpace(group.Name)
	group.Kind = strings.TrimSpace(group.Kind)
	group.Description = strings.TrimSpace(group.Description)
	switch {
	case group.Name == "":
		return group, apierr.Invalidf("a group needs a name")
	case utf8.RuneCountInString(group.Name) > entities.MaxGroupNameLength:
		return group, apierr.Invalidf("a group's name is at most %d characters", entities.MaxGroupNameLength)
	case strings.IndexFunc(group.Name, unicode.IsControl) >= 0:
		return group, apierr.Invalidf("a group's name cannot hold control characters")
	case utf8.RuneCountInString(group.Kind) > entities.MaxGroupKindLength:
		return group, apierr.Invalidf("a kind is at most %d characters", entities.MaxGroupKindLength)
	case strings.IndexFunc(group.Kind, unicode.IsControl) >= 0:
		return group, apierr.Invalidf("a kind cannot hold control characters")
	case utf8.RuneCountInString(group.Description) > maxGroupDescriptionLength:
		return group, apierr.Invalidf("a description is at most %d characters", maxGroupDescriptionLength)
	case group.Parent != nil && *group.Parent == uuid.Nil:
		return group, apierr.Invalidf("parent_id has no id; leave it out to put the group at the top")
	}
	return group, nil
}
