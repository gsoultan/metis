// Package inboxapps serves the administrators' routes for inbox apps.
package inboxapps

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	httptransport "github.com/go-kit/kit/transport/http"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/endpoints/inboxapp"
	"github.com/gsoultan/metis/server/transports/https/common"
)

// maxRequestBytes bounds a request: a name and at most fifty unit names.
const maxRequestBytes = 32 << 10

func RegisterHandlers(m *http.ServeMux, eps inboxapp.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/inbox-apps", httptransport.NewServer(
		eps.ListInboxApps,
		func(context.Context, *http.Request) (any, error) { return inboxapp.ListRequest{}, nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/inbox-apps", httptransport.NewServer(
		eps.CreateInboxApp,
		decodeCreate,
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/inbox-apps/{id}/rotate", httptransport.NewServer(
		eps.RotateInboxApp,
		decodeRotate,
		common.EncodeResponse,
		options...,
	))
	// People's own keys are set beside the apps: both are how an
	// organization's people's inboxes are reached from outside.
	m.Handle("GET /api/v1/inbox-apps/personal-keys", httptransport.NewServer(
		eps.GetPersonalKeyPolicy,
		func(context.Context, *http.Request) (any, error) { return inboxapp.PolicyRequest{}, nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/inbox-apps/personal-keys", httptransport.NewServer(
		eps.SetPersonalKeyPolicy,
		func(_ context.Context, r *http.Request) (any, error) {
			var req inboxapp.SetPolicyRequest
			if err := decodeBody(r, &req); err != nil {
				return nil, err
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/inbox-apps/{id}", httptransport.NewServer(
		eps.RevokeInboxApp,
		func(_ context.Context, r *http.Request) (any, error) {
			return inboxapp.IDRequest{ID: r.PathValue("id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
}

func decodeCreate(_ context.Context, r *http.Request) (any, error) {
	var req inboxapp.CreateRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	return req, nil
}

func decodeRotate(_ context.Context, r *http.Request) (any, error) {
	var req inboxapp.RotateRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	req.ID = r.PathValue("id")
	return req, nil
}

// decodeBody reads one JSON object with no unknown field, or an empty body.
func decodeBody(r *http.Request, into any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return apierr.Invalidf("this request could not be read: %v", err)
	}
	return nil
}
