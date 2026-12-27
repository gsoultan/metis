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

// MakeListOrganizationPersonFieldsEndpoint answers the fields an
// organization keeps about its people, which all its projects share.
func MakeListOrganizationPersonFieldsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListPersonFieldsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListPersonFieldsRequest, got %T", request)
		}
		organizationID, err := parseOrganization(req.OrganizationID)
		if err != nil {
			return ListPersonFieldsResponse{Fields: []entities.PersonField{}, Err: err}, nil
		}
		fields, err := s.ListOrganizationPersonFields(ctx, organizationID)
		if fields == nil {
			fields = []entities.PersonField{}
		}
		return ListPersonFieldsResponse{Fields: fields, Err: err}, nil
	}
}

// MakeSaveOrganizationPersonFieldEndpoint defines an organization's field or
// changes one. The key comes from the path, so a body cannot change which
// field it edits; who may read the values is an administrator's to change,
// as from a project.
func MakeSaveOrganizationPersonFieldEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SavePersonFieldRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SavePersonFieldRequest, got %T", request)
		}
		organizationID, err := parseOrganization(req.OrganizationID)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		current, err := s.ListOrganizationPersonFields(ctx, organizationID)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		visibility, err := visibilityToSave(ctx, current, req.Key, req.Visibility)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		field := entities.PersonField{Key: req.Key, Label: req.Label, Kind: req.Kind, Options: req.Options, Position: req.Position, Visibility: visibility}
		saved, err := s.SaveOrganizationPersonField(ctx, organizationID, field, actor)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		return PersonFieldResponse{Field: &saved}, nil
	}
}

// MakeDeleteOrganizationPersonFieldEndpoint removes an organization's field
// and its people's values for it, in every project.
func MakeDeleteOrganizationPersonFieldEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(DeletePersonFieldRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a DeletePersonFieldRequest, got %T", request)
		}
		organizationID, err := parseOrganization(req.OrganizationID)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return PersonFieldResponse{Err: err}, nil
		}
		return PersonFieldResponse{Err: s.DeleteOrganizationPersonField(ctx, organizationID, req.Key, actor)}, nil
	}
}

// parseOrganization reads the organization a path names.
func parseOrganization(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apierr.Invalidf("organization %q is not a valid identifier", raw)
	}
	return id, nil
}
