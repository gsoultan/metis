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

// maxRequestBytes bounds every request here: an account id, or a reason of
// 1024 characters of up to four bytes each.
const maxRequestBytes = 8 << 10

func RegisterHandlers(m *http.ServeMux, eps platformteam.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/platform/me", httptransport.NewServer(
		eps.Standing, noRequest, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/platform/team", httptransport.NewServer(
		eps.ListTeam, noRequest, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/team", httptransport.NewServer(
		eps.AddSuperAdmin, decodeAccount, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/team/accounts", httptransport.NewServer(
		eps.CreateSuperAdmin, decodeNewAccount, common.EncodeResponse, options...))
	m.Handle("DELETE /api/v1/platform/team/{id}", httptransport.NewServer(
		eps.RemoveSuperAdmin, decodePathAccount, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/ownership/offer", httptransport.NewServer(
		eps.OfferOwnership, decodeAccount, common.EncodeResponse, options...))
	m.Handle("DELETE /api/v1/platform/ownership/offer", httptransport.NewServer(
		eps.WithdrawOwnership, noRequest, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/ownership/accept", httptransport.NewServer(
		eps.AcceptOwnership, noRequest, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/platform/organizations", httptransport.NewServer(
		eps.ListPlatformOrganizations, noRequest, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/organizations/{id}/suspend", httptransport.NewServer(
		eps.SuspendOrganization, decodeSuspension, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/organizations/{id}/reactivate", httptransport.NewServer(
		eps.ReactivateOrganization, decodePathOrganization, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/organizations", httptransport.NewServer(
		eps.CreatePlatformOrganization, decodeNewOrganization, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/organizations/{id}/administrators", httptransport.NewServer(
		eps.AddOrganizationAdministrator, decodeAdministrator, common.EncodeResponse, options...))
	m.Handle("DELETE /api/v1/platform/organizations/{id}", httptransport.NewServer(
		eps.DeletePlatformOrganization, decodeDeletion, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/platform/overview", httptransport.NewServer(
		eps.Overview, noRequest, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/platform/assignments", httptransport.NewServer(
		eps.ListMyAssignments, noRequest, common.EncodeResponse, options...))
	m.Handle("POST /api/v1/platform/organizations/{id}/assignment", httptransport.NewServer(
		eps.AssignToOrganization, decodeAssignment, common.EncodeResponse, options...))
	m.Handle("DELETE /api/v1/platform/organizations/{id}/assignment", httptransport.NewServer(
		eps.EndAssignment, decodePathOrganization, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/platform/organizations/{id}/assignments", httptransport.NewServer(
		eps.ListOrganizationAssignments, decodePathOrganization, common.EncodeResponse, options...))
	m.Handle("GET /api/v1/organizations/platform-access", httptransport.NewServer(
		eps.ListPlatformAccess, noRequest, common.EncodeResponse, options...))
}

// decodeAssignment reads the role, reason and days from the body and the
// organization from the path.
func decodeAssignment(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.AssignmentRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	req.OrganizationID = r.PathValue("id")
	return req, nil
}

func decodePathOrganization(_ context.Context, r *http.Request) (any, error) {
	return platformteam.OrganizationRequest{OrganizationID: r.PathValue("id")}, nil
}

// decodeSuspension reads the reason from the body and the organization from
// the path.
func decodeSuspension(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.OrganizationRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	req.OrganizationID = r.PathValue("id")
	return req, nil
}

func decodeNewOrganization(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.NewOrganizationRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	return req, nil
}

// decodeAdministrator reads who is to be an administrator from the body and
// the organization from the path.
func decodeAdministrator(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.AddAdministratorRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	req.OrganizationID = r.PathValue("id")
	return req, nil
}

// decodeDeletion reads the typed name from the body and the organization from
// the path.
func decodeDeletion(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.DeleteOrganizationRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	req.OrganizationID = r.PathValue("id")
	return req, nil
}

func noRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func decodePathAccount(_ context.Context, r *http.Request) (any, error) {
	return platformteam.AccountRequest{AccountID: r.PathValue("id")}, nil
}

// decodeAccount reads one JSON object and refuses fields nobody declared.
func decodeAccount(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.AccountRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	return req, nil
}

func decodeNewAccount(_ context.Context, r *http.Request) (any, error) {
	var req platformteam.NewAccountRequest
	if err := decodeStrict(r, &req); err != nil {
		return nil, err
	}
	return req, nil
}

func decodeStrict(r *http.Request, into any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return apierr.Invalidf("this request could not be read: %v", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return apierr.Invalidf("this request could not be read: something follows the JSON object")
	}
	return nil
}
