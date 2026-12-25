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

// ListParticipantUsesRequest asks what still needs each of a project's people.
type ListParticipantUsesRequest struct {
	ProjectID string `json:"project_id"`
}

type ListParticipantUsesResponse struct {
	People []entities.PersonUsage `json:"people"`
	Err    error                  `json:"err,omitzero"`
}

func (r ListParticipantUsesResponse) Failed() error { return r.Err }

// CleanUpParticipantsRequest names the people to take out of the project's
// People, each one nothing should still need.
type CleanUpParticipantsRequest struct {
	ProjectID string   `json:"project_id"`
	IDs       []string `json:"ids"`
}

type CleanUpParticipantsResponse struct {
	Result entities.PeopleCleanUp `json:"result"`
	Err    error                  `json:"err,omitzero"`
}

func (r CleanUpParticipantsResponse) Failed() error { return r.Err }

// MakeListParticipantUsesEndpoint answers a project's people with what still
// needs each of them.
func MakeListParticipantUsesEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListParticipantUsesRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListParticipantUsesRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return ListParticipantUsesResponse{People: []entities.PersonUsage{}, Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		people, err := s.PeopleUsage(ctx, projectID)
		if people == nil {
			people = []entities.PersonUsage{}
		}
		return ListParticipantUsesResponse{People: people, Err: err}, nil
	}
}

// MakeCleanUpParticipantsEndpoint takes the named people nothing needs out of
// the project's People.
func MakeCleanUpParticipantsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(CleanUpParticipantsRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a CleanUpParticipantsRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return CleanUpParticipantsResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		ids := make([]uuid.UUID, 0, len(req.IDs))
		for _, raw := range req.IDs {
			id, err := uuid.Parse(raw)
			if err != nil {
				return CleanUpParticipantsResponse{Err: apierr.Invalidf("id %q is not a valid identifier: %v", raw, err)}, nil
			}
			ids = append(ids, id)
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return CleanUpParticipantsResponse{Err: err}, nil
		}
		result, err := s.CleanUpPeople(ctx, projectID, ids, actor)
		return CleanUpParticipantsResponse{Result: result, Err: err}, nil
	}
}
