package impl

import (
	"context"
	"errors"
	"slices"
	"sort"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/peoplematch"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
)

// What the server's log says of a change to an organization's person fields. The
// values are not said: they are facts about people. Who changed what, and
// whose, is.
const (
	personFieldSaved   = "A person field was defined or changed."
	personFieldDeleted = "A person field was deleted."
	personFieldsSet    = "A person's fields were changed."
)

// errNoPersonFields refuses on a service built without them.
var errNoPersonFields = apierr.Invalidf("this server keeps no person fields")

func (s *workflowUserService) ListPersonFields(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error) {
	if s.fields == nil {
		return nil, errNoPersonFields
	}
	if projectID == uuid.Nil {
		return nil, apierr.Invalidf("a project is required")
	}
	return s.fields.ListByProject(ctx, projectID)
}

func (s *workflowUserService) ListOrganizationPersonFields(ctx context.Context, organizationID uuid.UUID) ([]entities.PersonField, error) {
	if s.fields == nil {
		return nil, errNoPersonFields
	}
	if organizationID == uuid.Nil {
		return nil, apierr.Invalidf("an organization is required")
	}
	return s.fields.ListByOrganization(ctx, organizationID)
}

// SavePersonField defines a field of the project's organization or changes
// one, from the project.
func (s *workflowUserService) SavePersonField(ctx context.Context, projectID uuid.UUID, field entities.PersonField, actor string) (entities.PersonField, error) {
	existing, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return entities.PersonField{}, err
	}
	field.Project = &entities.Project{ID: projectID}
	field.OrganizationID = uuid.Nil
	return s.savePersonField(ctx, existing, field, actor)
}

func (s *workflowUserService) SaveOrganizationPersonField(ctx context.Context, organizationID uuid.UUID, field entities.PersonField, actor string) (entities.PersonField, error) {
	existing, err := s.ListOrganizationPersonFields(ctx, organizationID)
	if err != nil {
		return entities.PersonField{}, err
	}
	field.Project = nil
	field.OrganizationID = organizationID
	return s.savePersonField(ctx, existing, field, actor)
}

// savePersonField defines a field or changes one, among the organization's
// existing fields. A new field goes after the others unless it says where;
// a changed one keeps its kind, because every person's value was checked
// against the kind it had.
func (s *workflowUserService) savePersonField(ctx context.Context, existing []entities.PersonField, field entities.PersonField, actor string) (entities.PersonField, error) {
	field, err := personfields.Normalize(field)
	if err != nil {
		return entities.PersonField{}, apierr.Invalidf("%s", err.Error())
	}
	index := slices.IndexFunc(existing, func(f entities.PersonField) bool { return f.Key == field.Key })
	switch {
	case index >= 0 && existing[index].Kind != field.Kind:
		return entities.PersonField{}, apierr.Invalidf("%s is a %s field and stays one; to keep another kind of value, add a new field",
			existing[index].Label, existing[index].Kind)
	case index < 0 && len(existing) >= personfields.MaxFields:
		return entities.PersonField{}, apierr.Invalidf("an organization keeps at most %d person fields", personfields.MaxFields)
	case index < 0 && field.Position == 0:
		field.Position = len(existing) + 1
	}
	saved, err := s.fields.Save(ctx, field)
	if err != nil {
		return entities.PersonField{}, err
	}
	event := log.Info().Str("actor", actor).Str("organization", saved.OrganizationID.String())
	if field.Project != nil {
		event = event.Str("project", field.Project.ID.String())
	}
	event.Str("field", saved.Key).Str("visibility", saved.Visibility.Who).Strs("visibility_roles", saved.Visibility.Roles).Msg(personFieldSaved)
	return saved, nil
}

// DeletePersonField removes a field of the project's organization and its
// people's values for it, together.
func (s *workflowUserService) DeletePersonField(ctx context.Context, projectID uuid.UUID, key, actor string) error {
	if s.fields == nil {
		return errNoPersonFields
	}
	if projectID == uuid.Nil {
		return apierr.Invalidf("a project is required")
	}
	if err := s.fields.DeleteInProject(ctx, projectID, key); err != nil {
		return err
	}
	log.Info().Str("actor", actor).Str("project", projectID.String()).Str("field", key).Msg(personFieldDeleted)
	return nil
}

func (s *workflowUserService) DeleteOrganizationPersonField(ctx context.Context, organizationID uuid.UUID, key, actor string) error {
	if s.fields == nil {
		return errNoPersonFields
	}
	if organizationID == uuid.Nil {
		return apierr.Invalidf("an organization is required")
	}
	if err := s.fields.DeleteInOrganization(ctx, organizationID, key); err != nil {
		return err
	}
	log.Info().Str("actor", actor).Str("organization", organizationID.String()).Str("field", key).Msg(personFieldDeleted)
	return nil
}

// SetWorkflowUserFields checks a person's values against the project's
// fields and applies them.
func (s *workflowUserService) SetWorkflowUserFields(ctx context.Context, projectID, id uuid.UUID, values map[string]string, actor string) (map[string]string, error) {
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return nil, err
	}
	cleaned, err := personfields.Clean(fields, values)
	if err != nil {
		return nil, apierr.Invalidf("%s", err.Error())
	}
	set, err := s.participants.SetFields(ctx, projectID, id, cleaned)
	if err != nil {
		return nil, err
	}
	log.Info().Str("actor", actor).Str("project", projectID.String()).Str("participant", id.String()).
		Strs("fields", sortedKeys(cleaned)).Msg(personFieldsSet)
	return set, nil
}

// StarterOf is the person a run's starter variable keeps: their name, their
// teams and their field values, as the directory has them now.
//
// Somebody inactive is not found: a run they start records that they started
// it, and keeps nothing a step could route by, rather than routing by the
// facts of somebody who has left.
//
// A field only some may read is left out: the starter variable is read by
// whoever reads the run. A rule that routes by such a field reads it from
// People when the task is made.
func (s *workflowUserService) StarterOf(ctx context.Context, projectID uuid.UUID, username string) (entities.Starter, bool, error) {
	starter, found, err := s.wholeStarterOf(ctx, projectID, username)
	if err != nil || !found || len(starter.Fields) == 0 {
		return starter, found, err
	}
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return entities.Starter{}, false, err
	}
	starter.Fields = withoutRestricted(fields, starter.Fields)
	return starter, true, nil
}

// withoutRestricted is values with the fields only some may read left out.
func withoutRestricted(fields []entities.PersonField, values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	for _, field := range fields {
		if field.Visibility.Restricted() {
			delete(out, field.Key)
		}
	}
	return out
}

// wholeStarterOf is StarterOf with every field, for a rule to read.
func (s *workflowUserService) wholeStarterOf(ctx context.Context, projectID uuid.UUID, username string) (entities.Starter, bool, error) {
	if s.fields == nil || username == "" {
		return entities.Starter{}, false, nil
	}
	person, err := s.participants.GetByUsername(ctx, projectID, username)
	if errors.Is(err, apierr.ErrNotFound) {
		return entities.Starter{}, false, nil
	}
	if err != nil {
		return entities.Starter{}, false, err
	}
	if !person.Active {
		return entities.Starter{}, false, nil
	}
	groups, err := s.directory.GroupsOf(ctx, person.ID, projectID)
	if err != nil {
		return entities.Starter{}, false, err
	}
	teams := make([]string, 0, len(groups))
	for _, group := range groups {
		teams = append(teams, group.Name)
	}
	sort.Strings(teams)
	fields, err := s.ListPersonFields(ctx, projectID)
	if err != nil {
		return entities.Starter{}, false, err
	}
	// The starter's title and manager ride along with their fields, so a
	// decision table reads starter.title and a rule finds the starter's
	// manager as it would from a field.
	return entities.Starter{
		Username: person.Username, DisplayName: person.DisplayName, Teams: teams,
		Fields: peoplematch.StarterFields(person, fields),
	}, true, nil
}
