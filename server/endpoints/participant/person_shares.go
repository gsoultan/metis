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

// SharePersonRequest shares one of the organization's people with another
// organization.
type SharePersonRequest struct {
	OrganizationGroupRequest
	// To is the organization to share them with.
	To string `json:"organization_id"`
}

// PersonShareRequest names one of the organization's shares.
type PersonShareRequest struct {
	OrganizationGroupRequest
	ShareID string `json:"-"`
	DryRun  bool   `json:"-"`
}

type PersonShareResponse struct {
	Share entities.PersonShare `json:"share"`
	Err   error                `json:"err,omitzero"`
}

func (r PersonShareResponse) Failed() error { return r.Err }

type ListPersonSharesResponse struct {
	entities.PersonShares
	Err error `json:"err,omitzero"`
}

func (r ListPersonSharesResponse) Failed() error { return r.Err }

type EndPersonShareResponse struct {
	entities.ShareEnding
	Err error `json:"err,omitzero"`
}

func (r EndPersonShareResponse) Failed() error { return r.Err }

func (r PersonShareRequest) shareID() (uuid.UUID, error) {
	id, err := uuid.Parse(r.ShareID)
	if err != nil {
		return id, apierr.Invalidf("share id %q is not a valid identifier: %v", r.ShareID, err)
	}
	return id, nil
}

// MakeSharePersonEndpoint shares a person with another organization.
func MakeSharePersonEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SharePersonRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SharePersonRequest, got %T", request)
		}
		organizationID, _, personID, err := req.ids(false, true)
		if err != nil {
			return PersonShareResponse{Err: err}, nil
		}
		to, err := uuid.Parse(req.To)
		if err != nil {
			return PersonShareResponse{Err: apierr.Invalidf("organization_id %q is not a valid identifier: %v", req.To, err)}, nil
		}
		share, err := s.SharePerson(ctx, organizationID, personID, to)
		return PersonShareResponse{Share: share, Err: err}, nil
	}
}

// MakeListPersonSharesEndpoint lists the organization's shares.
func MakeListPersonSharesEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return ListPersonSharesResponse{Err: err}, nil
		}
		shares, err := s.ListPersonShares(ctx, organizationID)
		return ListPersonSharesResponse{PersonShares: shares, Err: err}, nil
	}
}

// MakeAcceptPersonShareEndpoint accepts a share made with the organization.
func MakeAcceptPersonShareEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(PersonShareRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a PersonShareRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return PersonShareResponse{Err: err}, nil
		}
		shareID, err := req.shareID()
		if err != nil {
			return PersonShareResponse{Err: err}, nil
		}
		share, err := s.AcceptPersonShare(ctx, organizationID, shareID)
		return PersonShareResponse{Share: share, Err: err}, nil
	}
}

// MakeEndPersonShareEndpoint ends a share, or says what ending it would do.
func MakeEndPersonShareEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(PersonShareRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a PersonShareRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return EndPersonShareResponse{Err: err}, nil
		}
		shareID, err := req.shareID()
		if err != nil {
			return EndPersonShareResponse{Err: err}, nil
		}
		ending, err := s.EndPersonShare(ctx, organizationID, shareID, req.DryRun)
		return EndPersonShareResponse{ShareEnding: ending, Err: err}, nil
	}
}
