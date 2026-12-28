// Package inboxapp is the administrators' half of inbox apps: making,
// listing, rotating and revoking the keys an organization gives third-party
// apps. The apps' own calls are the People routes.
package inboxapp

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
	servicecontracts "github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/endpoints/principal"
)

// Endpoints manage one organization's inbox apps: the organization the
// request acts in, as the tenant resolved from the token.
type Endpoints struct {
	ListInboxApps  endpoint.Endpoint
	CreateInboxApp endpoint.Endpoint
	RotateInboxApp endpoint.Endpoint
	RevokeInboxApp endpoint.Endpoint

	GetPersonalKeyPolicy endpoint.Endpoint
	SetPersonalKeyPolicy endpoint.Endpoint
}

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	return Endpoints{
		ListInboxApps:  makeList(s),
		CreateInboxApp: makeCreate(s),
		RotateInboxApp: makeRotate(s),
		RevokeInboxApp: makeRevoke(s),

		GetPersonalKeyPolicy: makeGetPolicy(s),
		SetPersonalKeyPolicy: makeSetPolicy(s),
	}
}

// organization is the one the request acts in. None is refused: an app is
// always an organization's.
func organization(ctx context.Context) (uuid.UUID, error) {
	org := entities.ActingOrganization(ctx)
	if org == uuid.Nil {
		return uuid.Nil, apierr.Invalidf("choose the organization the inbox apps belong to")
	}
	return org, nil
}

func makeList(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		if _, ok := request.(ListRequest); !ok {
			return nil, fmt.Errorf("inbox app: expected a ListRequest, got %T", request)
		}
		org, err := organization(ctx)
		if err != nil {
			return ListResponse{Err: err}, nil
		}
		apps, err := s.ListInboxApps(ctx, org)
		if err != nil {
			return ListResponse{Err: err}, nil
		}
		if apps == nil {
			apps = []entities.InboxApp{}
		}
		return ListResponse{Apps: apps}, nil
	}
}

func makeCreate(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(CreateRequest)
		if !ok {
			return nil, fmt.Errorf("inbox app: expected a CreateRequest, got %T", request)
		}
		org, err := organization(ctx)
		if err != nil {
			return MadeResponse{Err: err}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return MadeResponse{Err: err}, nil
		}
		app, token, err := s.CreateInboxApp(ctx, org, actor, servicecontracts.InboxAppDraft{
			Name: req.Name, AllPeople: req.AllPeople, Units: req.Units, IncludeInside: req.IncludeInside,
			CanClaim: req.CanClaim, CanComplete: req.CanComplete, ExpiresAt: req.ExpiresAt,
		})
		if err != nil {
			return MadeResponse{Err: err}, nil
		}
		return MadeResponse{App: &app, Token: token}, nil
	}
}

func makeRotate(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(RotateRequest)
		if !ok {
			return nil, fmt.Errorf("inbox app: expected a RotateRequest, got %T", request)
		}
		org, err := organization(ctx)
		if err != nil {
			return MadeResponse{Err: err}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return MadeResponse{Err: apierr.Invalidf("id %q is not a valid identifier", req.ID)}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return MadeResponse{Err: err}, nil
		}
		app, token, err := s.RotateInboxApp(ctx, org, id, actor, req.ExpiresAt)
		if err != nil {
			return MadeResponse{Err: err}, nil
		}
		return MadeResponse{App: &app, Token: token}, nil
	}
}

func makeRevoke(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(IDRequest)
		if !ok {
			return nil, fmt.Errorf("inbox app: expected an IDRequest, got %T", request)
		}
		org, err := organization(ctx)
		if err != nil {
			return RevokeResponse{Err: err}, nil
		}
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return RevokeResponse{Err: apierr.Invalidf("id %q is not a valid identifier", req.ID)}, nil
		}
		return RevokeResponse{Err: s.RevokeInboxApp(ctx, org, id)}, nil
	}
}

func makeGetPolicy(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		if _, ok := request.(PolicyRequest); !ok {
			return nil, fmt.Errorf("inbox app: expected a PolicyRequest, got %T", request)
		}
		org, err := organization(ctx)
		if err != nil {
			return PolicyResponse{Err: err}, nil
		}
		policy, err := s.GetPersonalKeyPolicy(ctx, org)
		if err != nil {
			return PolicyResponse{Err: err}, nil
		}
		return PolicyResponse{Policy: &policy}, nil
	}
}

func makeSetPolicy(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetPolicyRequest)
		if !ok {
			return nil, fmt.Errorf("inbox app: expected a SetPolicyRequest, got %T", request)
		}
		org, err := organization(ctx)
		if err != nil {
			return PolicyResponse{Err: err}, nil
		}
		actor, err := principal.Username(ctx)
		if err != nil {
			return PolicyResponse{Err: err}, nil
		}
		policy, err := s.SetPersonalKeyPolicy(ctx, org, actor, req.KeysOn, req.MaxDays)
		if err != nil {
			return PolicyResponse{Err: err}, nil
		}
		return PolicyResponse{Policy: &policy}, nil
	}
}
