// Package platformteam serves the platform team: who runs the installation
// above every organization, and the handing over of its ownership.
package platformteam

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	httptransport "github.com/go-kit/kit/transport/http"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/endpoints/platformteam"
	"github.com/gsoultan/metis/server/transports/https/common"
)

// maxRequestBytes bounds every request here: an account id at most.
const maxRequestBytes = 4 << 10

func RegisterHandlers(m *http.ServeMux, eps platformteam.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/platform/me", httptransport.NewServer(
		eps.Standing, noRequest, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/platform/team", httptransport.NewServer(
		eps.ListTeam, noRequest, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/team", httptransport.NewServer(
		eps.AddSuperAdmin, decodeAccount, common.EncodeResponse, options...))
	m.Handle("DELETE /api/v1/platform/team/{id}", httptransport.NewServer(
		eps.RemoveSuperAdmin, decodePathAccount, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/ownership/offer", httptransport.NewServer(
		eps.OfferOwnership, decodeAccount, common.EncodeResponse, options...))
	m.Handle("DELETE /api/v1/platform/ownership/offer", httptransport.NewServer(
		eps.WithdrawOwnership, noRequest, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/ownership/accept", httptransport.NewServer(
		eps.AcceptOwnership, noRequest, common.EncodeResponse, options...))
}

func noRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func decodePathAccount(_ context.Context, r *http.Request) (any, error) {
	return platformteam.AccountRequest{AccountID: r.PathValue("id")}, nil
}

// decodeAccount reads one JSON object and refuses fields nobody declared.
func decodeAccount(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.AccountRequest
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, apierr.Invalidf("this request could not be read: %v", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, apierr.Invalidf("this request could not be read: something follows the JSON object")
	}
	return req, nil
}
