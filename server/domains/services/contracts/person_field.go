package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

// PersonFieldService manages the facts an organization keeps about its
// people — department, location, grade — and each person's values for them.
// The fields are the organization's and its projects share them: a call that
// names a project acts on its organization's fields.
//
// They are administrators' data. A process routes work by them, so nothing a
// person can do for themselves, and nothing a run is started or completed
// with, ever sets them.
type PersonFieldService interface {
	// ListPersonFields returns the fields of a project's organization in the
	// order they are shown.
	ListPersonFields(ctx context.Context, projectID uuid.UUID) ([]entities.PersonField, error)
	// ListOrganizationPersonFields returns an organization's fields in the
	// order they are shown.
	ListOrganizationPersonFields(ctx context.Context, organizationID uuid.UUID) ([]entities.PersonField, error)
	// SavePersonField defines a field of the project's organization, or
	// changes the label, options or place of the one with its key. A field's
	// kind cannot change once defined.
	SavePersonField(ctx context.Context, projectID uuid.UUID, field entities.PersonField, actor string) (entities.PersonField, error)
	// SaveOrganizationPersonField is SavePersonField for an organization
	// named directly.
	SaveOrganizationPersonField(ctx context.Context, organizationID uuid.UUID, field entities.PersonField, actor string) (entities.PersonField, error)
	// DeletePersonField removes a field of the project's organization and
	// its people's values for it.
	DeletePersonField(ctx context.Context, projectID uuid.UUID, key, actor string) error
	// DeleteOrganizationPersonField is DeletePersonField for an organization
	// named directly.
	DeleteOrganizationPersonField(ctx context.Context, organizationID uuid.UUID, key, actor string) error
	// SetWorkflowUserFields sets or clears a person's values — an empty value
	// clears one — and returns all of them as they now are.
	SetWorkflowUserFields(ctx context.Context, projectID, id uuid.UUID, values map[string]string, actor string) (map[string]string, error)
	// StarterOf is the person in the project's People with that username, as
	// a run they start keeps them. Nobody by that name, or somebody no longer
	// active, is not found.
	StarterOf(ctx context.Context, projectID uuid.UUID, username string) (entities.Starter, bool, error)

	// MatchPeople is who in the project a people-match rule offers a task
	// to, for one run. Nobody matching is an outcome, not an error: the
	// outcome says why and names the fallback team if the rule has one.
	MatchPeople(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, run entities.MatchRun) (entities.MatchOutcome, error)
	// PreviewPeopleMatch is who a rule a designer is still writing would
	// offer a task to, for a request by starter with these variables, read
	// against People as it is now. A rule that cannot be deployed is
	// refused, as the deploy would refuse it.
	PreviewPeopleMatch(ctx context.Context, projectID uuid.UUID, rule entities.PeopleMatch, starter string, variables map[string]any) (entities.MatchOutcome, error)
}
