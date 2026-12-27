package participants

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	httptransport "github.com/go-kit/kit/transport/http"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/endpoints/participant"
	"github.com/gsoultan/metis/server/transports/https/common"
)

// maxFieldBody bounds a field definition or a person's values: thirty fields
// of 255 characters, or two hundred options of a hundred, with room to spare.
const maxFieldBody = 64 << 10

// registerFieldHandlers routes the fields an organization keeps about its
// people, from a project or from the organization, and a person's values for
// them. The project always comes from the query, the organization from the
// path.
func registerFieldHandlers(m *http.ServeMux, eps participant.Endpoints, options []httptransport.ServerOption) {
	m.Handle("GET /api/v1/person-fields", httptransport.NewServer(
		eps.ListPersonFields,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListPersonFieldsRequest{ProjectID: r.URL.Query().Get("project_id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/person-fields/{key}", httptransport.NewServer(
		eps.SavePersonField,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SavePersonFieldRequest{ProjectID: r.URL.Query().Get("project_id"), Key: r.PathValue("key")}
			if err := json.NewDecoder(io.LimitReader(r.Body, maxFieldBody)).Decode(&req); err != nil {
				return nil, apierr.Invalidf("the body must be JSON with the field's label, kind and, for a choice, its options: %v", err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/person-fields/{key}", httptransport.NewServer(
		eps.DeletePersonField,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.DeletePersonFieldRequest{ProjectID: r.URL.Query().Get("project_id"), Key: r.PathValue("key")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("GET /api/v1/organizations/{id}/person-fields", httptransport.NewServer(
		eps.ListOrganizationPersonFields,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.ListPersonFieldsRequest{OrganizationID: r.PathValue("id")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/organizations/{id}/person-fields/{key}", httptransport.NewServer(
		eps.SaveOrganizationPersonField,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SavePersonFieldRequest{OrganizationID: r.PathValue("id"), Key: r.PathValue("key")}
			if err := json.NewDecoder(io.LimitReader(r.Body, maxFieldBody)).Decode(&req); err != nil {
				return nil, apierr.Invalidf("the body must be JSON with the field's label, kind and, for a choice, its options: %v", err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/person-fields/{key}", httptransport.NewServer(
		eps.DeleteOrganizationPersonField,
		func(_ context.Context, r *http.Request) (any, error) {
			return participant.DeletePersonFieldRequest{OrganizationID: r.PathValue("id"), Key: r.PathValue("key")}, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/people-match/preview", httptransport.NewServer(
		eps.PreviewPeopleMatch,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.PreviewPeopleMatchRequest{ProjectID: r.URL.Query().Get("project_id")}
			decoder := json.NewDecoder(io.LimitReader(r.Body, maxFieldBody))
			decoder.UseNumber()
			if err := decoder.Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON with the rule and the request: {"match": {...}, "starter": "budi", "variables": {"amount": 1000}}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/participants/{id}/fields", httptransport.NewServer(
		eps.SetParticipantFields,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SetParticipantFieldsRequest{ProjectID: r.URL.Query().Get("project_id"), ID: r.PathValue("id")}
			if err := json.NewDecoder(io.LimitReader(r.Body, maxFieldBody)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON naming the values to set: {"fields": {"department": "Finance"}}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
}
