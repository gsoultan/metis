package participant

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
)

// GetPeopleScopeRequest asks which of the organization's people a project can
// give work to.
type GetPeopleScopeRequest struct {
	ProjectID string `json:"-"`
}

type GetPeopleScopeResponse struct {
	Scope entities.PeopleScope `json:"scope"`
	Err   error                `json:"err,omitzero"`
}

func (r GetPeopleScopeResponse) Failed() error { return r.Err }

// SetPeopleScopeRequest changes which of the organization's people a project
// can give work to. With DryRun it only says what the change would do.
type SetPeopleScopeRequest struct {
	ProjectID string `json:"-"`
	DryRun    bool   `json:"-"`
	entities.PeopleScope
	// Units is what the page calls the scope's groups: a caller may send
	// mode "units" with "units" in place of mode "groups" with "groups".
	Units []uuid.UUID `json:"units,omitzero"`
}

// scope is the request's scope with the unit names read as their group names.
func (r SetPeopleScopeRequest) scope() entities.PeopleScope {
	scope := r.PeopleScope
	if scope.Mode == entities.PeopleScopeUnits {
		scope.Mode = entities.PeopleScopeGroups
	}
	if len(scope.Groups) == 0 && len(r.Units) > 0 {
		scope.Groups = r.Units
	}
	return scope
}

type SetPeopleScopeResponse struct {
	entities.PeopleScopeImpact
	Err error `json:"err,omitzero"`
}

func (r SetPeopleScopeResponse) Failed() error { return r.Err }

// MakeGetPeopleScopeEndpoint returns a project's people scope.
func MakeGetPeopleScopeEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(GetPeopleScopeRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a GetPeopleScopeRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return GetPeopleScopeResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		scope, err := s.PeopleScope(ctx, projectID)
		return GetPeopleScopeResponse{Scope: scope, Err: err}, nil
	}
}

// MakeSetPeopleScopeEndpoint works out, and unless asked only to look makes,
// a change to a project's people scope.
func MakeSetPeopleScopeEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetPeopleScopeRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetPeopleScopeRequest, got %T", request)
		}
		projectID, err := uuid.Parse(req.ProjectID)
		if err != nil {
			return SetPeopleScopeResponse{Err: apierr.Invalidf("project_id %q is not a valid identifier: %v", req.ProjectID, err)}, nil
		}
		impact, err := s.SetPeopleScope(ctx, projectID, req.scope(), req.DryRun)
		return SetPeopleScopeResponse{PeopleScopeImpact: impact, Err: err}, nil
	}
}
