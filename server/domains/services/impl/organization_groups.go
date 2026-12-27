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
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

var errNoOrganizationGroups = apierr.Invalidf("this server does not manage an organization's groups")

func (s *workflowUserService) ListOrganizationGroups(ctx context.Context, organizationID uuid.UUID) ([]entities.OrganizationGroup, error) {
	if s.groups == nil {
		return nil, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil {
		return nil, apierr.Invalidf("an organization is required")
	}
	return s.groups.List(ctx, organizationID)
}

func (s *workflowUserService) OrganizationGroupMembers(ctx context.Context, organizationID, groupID uuid.UUID) ([]entities.GroupMember, error) {
	if s.groups == nil {
		return nil, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil || groupID == uuid.Nil {
		return nil, apierr.Invalidf("an organization and a group are required")
	}
	return s.groups.Members(ctx, organizationID, groupID)
}

func (s *workflowUserService) ChangeOrganizationGroup(ctx context.Context, organizationID, groupID uuid.UUID, change entities.GroupChange) (entities.OrganizationGroup, error) {
	if s.groups == nil {
		return entities.OrganizationGroup{}, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil || groupID == uuid.Nil {
		return entities.OrganizationGroup{}, apierr.Invalidf("an organization and a group are required")
	}
	cleaned, err := cleanGroupChange(change)
	if err != nil {
		return entities.OrganizationGroup{}, err
	}
	group, err := s.groups.Change(ctx, organizationID, groupID, cleaned)
	if err != nil {
		return group, err
	}
	if cleaned.Name != nil {
		log.Info().
			Str("organization_id", organizationID.String()).
			Str("group_id", groupID.String()).
			Str("name", group.Name).
			Strs("former_names", group.FormerNames).
			Str("changed_by", callerName(ctx)).
			Msg("A unit was renamed; its former names still reach it")
	}
	parent := ""
	if group.ParentID != nil {
		parent = group.ParentID.String()
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("group_id", groupID.String()).
		Str("kind", group.Kind).
		Str("parent_id", parent).
		Str("changed_by", callerName(ctx)).
		Msg("A group was moved or given a kind")
	return group, nil
}

func (s *workflowUserService) SetOrganizationGroupMember(ctx context.Context, organizationID, groupID, personID uuid.UUID, position entities.Position) error {
	if s.groups == nil {
		return errNoOrganizationGroups
	}
	if organizationID == uuid.Nil || groupID == uuid.Nil || personID == uuid.Nil {
		return apierr.Invalidf("an organization, a group and a person are required")
	}
	cleaned, err := cleanPosition(position)
	if err != nil {
		return err
	}
	if err := s.groups.SetMember(ctx, organizationID, groupID, personID, cleaned); err != nil {
		return err
	}
	// The title is left out of the log: it is about the person.
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("group_id", groupID.String()).
		Str("participant_id", personID.String()).
		Str("role", cleaned.Role).
		Bool("main", cleaned.Main).
		Bool("reports_to_set", cleaned.ReportsTo != nil).
		Str("changed_by", callerName(ctx)).
		Msg("A person's position in a group was set")
	return nil
}

func (s *workflowUserService) RemoveOrganizationGroupMember(ctx context.Context, organizationID, groupID, personID uuid.UUID) error {
	if s.groups == nil {
		return errNoOrganizationGroups
	}
	if organizationID == uuid.Nil || groupID == uuid.Nil || personID == uuid.Nil {
		return apierr.Invalidf("an organization, a group and a person are required")
	}
	if err := s.groups.RemoveMember(ctx, organizationID, groupID, personID); err != nil {
		return err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("group_id", groupID.String()).
		Str("participant_id", personID.String()).
		Str("changed_by", callerName(ctx)).
		Msg("A person was taken out of a group")
	return nil
}

// cleanGroupChange trims a name and a kind and refuses one that is empty, too
// long or carries control characters, and refuses a change that asks for nothing or for two
// places at once.
func cleanGroupChange(change entities.GroupChange) (entities.GroupChange, error) {
	if change.Name == nil && change.Kind == nil && change.Parent == nil && !change.ToTop {
		return change, apierr.Invalidf("say what to change: name, kind, parent_id or to_top")
	}
	if change.Name != nil {
		name := strings.TrimSpace(*change.Name)
		switch {
		case name == "":
			return change, apierr.Invalidf("a unit needs a name")
		case utf8.RuneCountInString(name) > entities.MaxGroupNameLength:
			return change, apierr.Invalidf("a unit's name is at most %d characters", entities.MaxGroupNameLength)
		case strings.IndexFunc(name, unicode.IsControl) >= 0:
			return change, apierr.Invalidf("a unit's name cannot hold control characters")
		}
		change.Name = &name
	}
	if change.Parent != nil && change.ToTop {
		return change, apierr.Invalidf("a group moves either into another group or to the top, not both")
	}
	if change.Parent != nil && *change.Parent == uuid.Nil {
		return change, apierr.Invalidf("parent_id has no id; use to_top to move a group to the top")
	}
	if change.Kind != nil {
		kind := strings.TrimSpace(*change.Kind)
		if utf8.RuneCountInString(kind) > entities.MaxGroupKindLength {
			return change, apierr.Invalidf("a kind is at most %d characters", entities.MaxGroupKindLength)
		}
		if strings.IndexFunc(kind, unicode.IsControl) >= 0 {
			return change, apierr.Invalidf("a kind cannot hold control characters")
		}
		change.Kind = &kind
	}
	return change, nil
}

// callerName is the signed-in caller's username, or empty.
func callerName(ctx context.Context) string {
	if caller := signedIn(ctx); caller != nil {
		return caller.Username
	}
	return ""
}

func (s *workflowUserService) PageOrganizationPeople(ctx context.Context, organizationID uuid.UUID, search string, page repocontracts.Pagination) (repocontracts.Page[entities.OrganizationPerson], error) {
	if s.groups == nil {
		return repocontracts.Page[entities.OrganizationPerson]{}, errNoOrganizationGroups
	}
	if organizationID == uuid.Nil {
		return repocontracts.Page[entities.OrganizationPerson]{}, apierr.Invalidf("an organization is required")
	}
	return s.groups.People(ctx, organizationID, strings.TrimSpace(search), page)
}

// DeleteOrganizationPerson removes a person from the organization. It is
// logged with who did it, because it takes them out of every project at once.
func (s *workflowUserService) DeleteOrganizationPerson(ctx context.Context, organizationID, personID uuid.UUID) error {
	if s.groups == nil {
		return errNoOrganizationGroups
	}
	if organizationID == uuid.Nil || personID == uuid.Nil {
		return apierr.Invalidf("an organization and a person are required")
	}
	if err := s.groups.DeletePerson(ctx, organizationID, personID); err != nil {
		return err
	}
	log.Info().
		Str("organization_id", organizationID.String()).
		Str("participant_id", personID.String()).
		Str("changed_by", callerName(ctx)).
		Msg("A person was deleted from the organization")
	return nil
}
