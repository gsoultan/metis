package participant

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
	"github.com/gsoultan/metis/server/endpoints/principal"
)

// MakeListPersonFieldsEndpoint answers the fields a project keeps about its
// people: the People page's columns and the designer's rule pickers.
func MakeListPersonFieldsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListPersonFieldsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListPersonFieldsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListPersonFieldsResponse{Fields: []entities.PersonField{}, Err: apierr.Invalidf("project_id %q is not a valid identifier", req.ProjectID)}, nil
		}
		fields, err := s.ListPersonFields(ctx, projectID)
		if fields == nil {
			fields = []entities.PersonField{}
		}
		return ListPersonFieldsResponse{Fields: fields, Err: err}, nil
	}
}

// MakeSavePersonFieldEndpoint defines a field or changes one. The key comes
// from the path, so a body cannot change which field it edits.
func MakeSavePersonFieldEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SavePersonFieldRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SavePersonFieldRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return PersonFieldResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier", req.ProjectID)}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		field := entities.PersonField{Key: req.Key, Label: req.Label, Kind: req.Kind, Options: req.Options, Position: req.Position}
		saved, err := s.SavePersonField(ctx, projectID, field, actor)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		return PersonFieldResponse{Field: &saved}, nil
	}
}

// MakeDeletePersonFieldEndpoint removes a field and everybody's value for it.
func MakeDeletePersonFieldEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(DeletePersonFieldRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a DeletePersonFieldRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return PersonFieldResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier", req.ProjectID)}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		return PersonFieldResponse{Err: s.DeletePersonField(ctx, projectID, req.Key, actor)}, nil
	}
}

// MakeSetParticipantFieldsEndpoint sets or clears a person's field values.
// Whoever manages People sets them; nobody sets their own, because no People
// sign-in reaches this.
func MakeSetParticipantFieldsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetParticipantFieldsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetParticipantFieldsRequest, got %T", request)
		}
		projectID, id, err := parseProjectAndParticipant(req.ProjectID, req.ID)
		if err != nil {
			return SetParticipantFieldsResponse{Err: err}, nil
		}
		if req.Fields == nil {
			return SetParticipantFieldsResponse{Err: apierr.Invalidf(`send the values to set: {"fields": {"department": "Finance"}}; an empty value clears one`)}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return SetParticipantFieldsResponse{Err: err}, nil
		}
		fields, err := s.SetWorkflowUserFields(ctx, projectID, id, req.Fields, actor)
		return SetParticipantFieldsResponse{Fields: fields, Err: err}, nil
	}
}

// MakePreviewPeopleMatchEndpoint answers who a rule would offer a task to,
// for a request the designer describes: the designer's "Try it".
func MakePreviewPeopleMatchEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(PreviewPeopleMatchRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a PreviewPeopleMatchRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return PreviewPeopleMatchResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier", req.ProjectID)}, nil
		}
		outcome, err := s.PreviewPeopleMatch(ctx, projectID, req.Match, req.Starter, req.Variables)
		if err != nil {
			return PreviewPeopleMatchResponse{Err: err}, nil
		}
		return PreviewPeopleMatchResponse{Outcome: &outcome}, nil
	}
}
