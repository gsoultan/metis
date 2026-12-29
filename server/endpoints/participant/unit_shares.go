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

// ShareUnitRequest shares one of the organization's units with another
// organization.
type ShareUnitRequest struct {
	OrganizationGroupRequest
	// To is the organization to share it with.
	To string `json:"organization_id"`
}

type UnitShareResponse struct {
	Share entities.UnitShare `json:"share"`
	Err   error              `json:"err,omitzero"`
}

func (r UnitShareResponse) Failed() error { return r.Err }

type ListUnitSharesResponse struct {
	entities.UnitShares
	Err error `json:"err,omitzero"`
}

func (r ListUnitSharesResponse) Failed() error { return r.Err }

type EndUnitShareResponse struct {
	entities.UnitShareEnding
	Err error `json:"err,omitzero"`
}

func (r EndUnitShareResponse) Failed() error { return r.Err }

// MakeShareUnitEndpoint shares a unit with another organization.
func MakeShareUnitEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ShareUnitRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ShareUnitRequest, got %T", request)
		}
		organizationID, unitID, _, err := req.ids(true, false)
		if err != nil {
			return UnitShareResponse{Err: err}, nil
		}
		to, err := uuid.Parse(req.To)
		if err != nil {
			return UnitShareResponse{Err: apierr.Invalidf("organization_id %q is not a valid identifier: %v", req.To, err)}, nil
		}
		share, err := s.ShareUnit(ctx, organizationID, unitID, to)
		return UnitShareResponse{Share: share, Err: err}, nil
	}
}

// MakeListUnitSharesEndpoint lists the organization's unit shares.
func MakeListUnitSharesEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return ListUnitSharesResponse{Err: err}, nil
		}
		shares, err := s.ListUnitShares(ctx, organizationID)
		return ListUnitSharesResponse{UnitShares: shares, Err: err}, nil
	}
}

// MakeAcceptUnitShareEndpoint accepts a unit share made with the
// organization.
func MakeAcceptUnitShareEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(PersonShareRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a PersonShareRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return UnitShareResponse{Err: err}, nil
		}
		shareID, err := req.shareID()
		if err != nil {
			return UnitShareResponse{Err: err}, nil
		}
		share, err := s.AcceptUnitShare(ctx, organizationID, shareID)
		return UnitShareResponse{Share: share, Err: err}, nil
	}
}

// MakeEndUnitShareEndpoint ends a unit share, or says what ending it would
// do.
func MakeEndUnitShareEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(PersonShareRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a PersonShareRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return EndUnitShareResponse{Err: err}, nil
		}
		shareID, err := req.shareID()
		if err != nil {
			return EndUnitShareResponse{Err: err}, nil
		}
		ending, err := s.EndUnitShare(ctx, organizationID, shareID, req.DryRun)
		return EndUnitShareResponse{UnitShareEnding: ending, Err: err}, nil
	}
}
