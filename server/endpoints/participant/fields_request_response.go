package participant

import "github.com/gsoultan/metis/server/domains/entities"

// ListPersonFieldsRequest names the project, or the organization, whose
// fields to list.
type ListPersonFieldsRequest struct {
	ProjectID      string `json:"-"`
	OrganizationID string `json:"-"`
}

type ListPersonFieldsResponse struct {
	Fields []entities.PersonField `json:"fields"`
	Err    error                  `json:"err,omitzero"`
}

func (r ListPersonFieldsResponse) Failed() error { return r.Err }

// SavePersonFieldRequest defines or changes the field the path names.
// It names the project it is saved from, or the organization.
type SavePersonFieldRequest struct {
	ProjectID      string   `json:"-"`
	OrganizationID string   `json:"-"`
	Key            string   `json:"-"`
	Label          string   `json:"label"`
	Kind           string   `json:"kind"`
	Options        []string `json:"options"`
	Position       int      `json:"position"`
	// Visibility is who may read people's values. Left out, the field keeps
	// what it had. Only an administrator changes it.
	Visibility *entities.FieldVisibility `json:"visibility,omitzero"`
}

type DeletePersonFieldRequest struct {
	ProjectID      string `json:"-"`
	OrganizationID string `json:"-"`
	Key            string `json:"-"`
}

type PersonFieldResponse struct {
	Field *entities.PersonField `json:"field,omitzero"`
	Err   error                 `json:"err,omitzero"`
}

func (r PersonFieldResponse) Failed() error { return r.Err }

// SetParticipantFieldsRequest sets the values it names and leaves the rest;
// an empty value clears one.
type SetParticipantFieldsRequest struct {
	ProjectID string            `json:"-"`
	ID        string            `json:"-"`
	Fields    map[string]string `json:"fields"`
}

type SetParticipantFieldsResponse struct {
	Fields map[string]string `json:"fields"`
	Err    error             `json:"err,omitzero"`
}

func (r SetParticipantFieldsResponse) Failed() error { return r.Err }

// PreviewPeopleMatchRequest is a rule and the request to read it against:
// who starts it, and the values the request carries.
type PreviewPeopleMatchRequest struct {
	ProjectID string               `json:"-"`
	Match     entities.PeopleMatch `json:"match"`
	Starter   string               `json:"starter,omitzero"`
	Variables map[string]any       `json:"variables,omitzero"`
}

type PreviewPeopleMatchResponse struct {
	Outcome *entities.MatchOutcome `json:"outcome,omitzero"`
	Err     error                  `json:"err,omitzero"`
}

func (r PreviewPeopleMatchResponse) Failed() error { return r.Err }
