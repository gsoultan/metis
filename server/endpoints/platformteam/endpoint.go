// Package platformteam is the platform team's endpoints: the owner and the
// super administrators who run the installation above every organization.
package platformteam

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
)

// Endpoints read and change the platform team.
type Endpoints struct {
	// Standing is what the signed-in account is on the platform. Any
	// signed-in account may ask.
	Standing endpoint.Endpoint

	ListTeam         endpoint.Endpoint
	AddSuperAdmin    endpoint.Endpoint
	RemoveSuperAdmin endpoint.Endpoint

	OfferOwnership    endpoint.Endpoint
	WithdrawOwnership endpoint.Endpoint
	// AcceptOwnership is taken up by the account the offer was made to.
	AcceptOwnership endpoint.Endpoint

	ListPlatformOrganizations endpoint.Endpoint
	SuspendOrganization       endpoint.Endpoint
	ReactivateOrganization    endpoint.Endpoint
}

// OrganizationRequest names one organization and, to suspend it, why.
type OrganizationRequest struct {
	OrganizationID string `json:"-"`
	Reason         string `json:"reason"`
}

// OrganizationsResponse is every organization, as the platform team sees it.
type OrganizationsResponse struct {
	Organizations []entities.PlatformOrganization `json:"organizations"`
	Err           error                           `json:"err,omitzero"`
}

func (r OrganizationsResponse) Failed() error { return r.Err }

// AccountRequest names one account by its id.
type AccountRequest struct {
	AccountID string `json:"account_id"`
}

// StandingResponse is the signed-in account's place on the platform.
type StandingResponse struct {
	entities.PlatformStanding
	Err error `json:"err,omitzero"`
}

func (r StandingResponse) Failed() error { return r.Err }

// TeamResponse is the whole team, the owner first.
type TeamResponse struct {
	Members []entities.PlatformTeamMember `json:"members"`
	Err     error                         `json:"err,omitzero"`
}

func (r TeamResponse) Failed() error { return r.Err }

// DoneResponse says whether the change was made.
type DoneResponse struct {
	Err error `json:"err,omitzero"`
}

func (r DoneResponse) Failed() error { return r.Err }

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	return Endpoints{
		Standing: func(ctx context.Context, _ any) (any, error) {
			standing, err := s.PlatformStanding(ctx)
			return StandingResponse{PlatformStanding: standing, Err: err}, nil
		},
		ListTeam: func(ctx context.Context, _ any) (any, error) {
			members, err := s.ListPlatformTeam(ctx)
			if err != nil {
				return TeamResponse{Err: err}, nil
			}
			return TeamResponse{Members: members}, nil
		},
		AddSuperAdmin: func(ctx context.Context, request any) (any, error) {
			id, err := accountOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.AddSuperAdmin(ctx, id)}, nil
		},
		RemoveSuperAdmin: func(ctx context.Context, request any) (any, error) {
			id, err := accountOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.RemoveSuperAdmin(ctx, id)}, nil
		},
		OfferOwnership: func(ctx context.Context, request any) (any, error) {
			id, err := accountOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.OfferPlatformOwnership(ctx, id)}, nil
		},
		WithdrawOwnership: func(ctx context.Context, _ any) (any, error) {
			return DoneResponse{Err: s.WithdrawPlatformOwnershipOffer(ctx)}, nil
		},
		AcceptOwnership: func(ctx context.Context, _ any) (any, error) {
			return DoneResponse{Err: s.AcceptPlatformOwnership(ctx)}, nil
		},
		ListPlatformOrganizations: func(ctx context.Context, _ any) (any, error) {
			orgs, err := s.ListPlatformOrganizations(ctx)
			if err != nil {
				return OrganizationsResponse{Err: err}, nil
			}
			return OrganizationsResponse{Organizations: orgs}, nil
		},
		SuspendOrganization: func(ctx context.Context, request any) (any, error) {
			id, reason, err := organizationOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.SuspendOrganization(ctx, id, reason)}, nil
		},
		ReactivateOrganization: func(ctx context.Context, request any) (any, error) {
			id, _, err := organizationOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.ReactivateOrganization(ctx, id)}, nil
		},
	}
}

func accountOf(request any) (uuid.UUID, error) {
	req, ok := request.(AccountRequest)
	if !ok {
		return uuid.Nil, fmt.Errorf("platformteam: expected an AccountRequest, got %T", request)
	}
	id, err := uuid.Parse(req.AccountID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apierr.Invalidf("%q is not an account id", req.AccountID)
	}
	return id, nil
}

func organizationOf(request any) (uuid.UUID, string, error) {
	req, ok := request.(OrganizationRequest)
	if !ok {
		return uuid.Nil, "", fmt.Errorf("platformteam: expected an OrganizationRequest, got %T", request)
	}
	id, err := uuid.Parse(req.OrganizationID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, "", apierr.Invalidf("%q is not an organization id", req.OrganizationID)
	}
	return id, req.Reason, nil
}
