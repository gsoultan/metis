// Package definitiondraft is the endpoints of the processes being designed:
// the designer's working copy of each, saved before it is deployed.
package definitiondraft

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
)

// Endpoints keep the drafts of a project's processes.
type Endpoints struct {
	ListDefinitionDrafts  endpoint.Endpoint
	GetDefinitionDraft    endpoint.Endpoint
	SaveDefinitionDraft   endpoint.Endpoint
	DeleteDefinitionDraft endpoint.Endpoint
}

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	return Endpoints{
		ListDefinitionDrafts:  makeListEndpoint(s),
		GetDefinitionDraft:    makeGetEndpoint(s),
		SaveDefinitionDraft:   makeSaveEndpoint(s),
		DeleteDefinitionDraft: makeDeleteEndpoint(s),
	}
}

func makeListEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListDraftsRequest)
		if !ok {
			return nil, fmt.Errorf("definition draft: expected a ListDraftsRequest, got %T", request)
		}
		projectID, err := parseProjectID(req.ProjectID)
		if err != nil {
			return ListDraftsResponse{Err: err}, nil
		}
		drafts, err := s.ListDefinitionDrafts(ctx, projectID)
		if err != nil {
			return ListDraftsResponse{Err: err}, nil
		}
		views := make([]DraftView, 0, len(drafts))
		for _, d := range drafts {
			views = append(views, ViewOf(d))
		}
		return ListDraftsResponse{Drafts: views}, nil
	}
}

func makeGetEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(GetDraftRequest)
		if !ok {
			return nil, fmt.Errorf("definition draft: expected a GetDraftRequest, got %T", request)
		}
		projectID, err := parseProjectID(req.ProjectID)
		if err != nil {
			return DraftResponse{Err: err}, nil
		}
		draft, err := s.GetDefinitionDraft(ctx, projectID, req.ProcessKey)
		if err != nil {
			return DraftResponse{Err: err}, nil
		}
		view := ViewOf(draft)
		return DraftResponse{Draft: &view}, nil
	}
}

func makeSaveEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SaveDraftRequest)
		if !ok {
			return nil, fmt.Errorf("definition draft: expected a SaveDraftRequest, got %T", request)
		}
		projectID, err := parseProjectID(req.ProjectID)
		if err != nil {
			return DraftResponse{Err: err}, nil
		}
		draft := entities.DefinitionDraft{
			Project:    &entities.Project{ID: projectID},
			ProcessKey: req.ProcessKey,
			Name:       req.Name,
			Content:    req.Content,
		}
		saved, err := s.SaveDefinitionDraft(ctx, draft, req.Revision)
		if err != nil {
			return DraftResponse{Err: err}, nil
		}
		view := ViewOf(saved)
		// The canvas is what the caller just sent; sending it back would
		// double every autosave's traffic for nothing.
		view.Content = nil
		return DraftResponse{Draft: &view}, nil
	}
}

func makeDeleteEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(DeleteDraftRequest)
		if !ok {
			return nil, fmt.Errorf("definition draft: expected a DeleteDraftRequest, got %T", request)
		}
		projectID, err := parseProjectID(req.ProjectID)
		if err != nil {
			return DeleteDraftResponse{Err: err}, nil
		}
		return DeleteDraftResponse{Err: s.DeleteDefinitionDraft(ctx, projectID, req.ProcessKey, req.Revision)}, nil
	}
}

func parseProjectID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apierr.Invalidf("%q is not a project id", raw)
	}
	return id, nil
}
