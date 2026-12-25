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

// roleBodyLimit bounds a role request's body: a name, a description, or a
// person's list of role names.
const roleBodyLimit = 16 << 10

// registerRoleHandlers serves an organization's roles and who holds them.
func registerRoleHandlers(m *http.ServeMux, eps participant.Endpoints, options []httptransport.ServerOption) {
	ids := func(r *http.Request) participant.WorkflowRoleRequest {
		return participant.WorkflowRoleRequest{OrganizationID: r.PathValue("id"), RoleID: r.PathValue("role"), PersonID: r.PathValue("person")}
	}
	m.Handle("GET /api/v1/organizations/{id}/people-roles", httptransport.NewServer(
		eps.ListWorkflowRoles,
		func(_ context.Context, r *http.Request) (any, error) { return ids(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("POST /api/v1/organizations/{id}/people-roles", httptransport.NewServer(
		eps.CreateWorkflowRole,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.CreateWorkflowRoleRequest{WorkflowRoleRequest: ids(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, roleBodyLimit)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"name": "Approver", "description": "Signs off requests"}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("PATCH /api/v1/organizations/{id}/people-roles/{role}", httptransport.NewServer(
		eps.ChangeWorkflowRole,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.ChangeWorkflowRoleRequest{WorkflowRoleRequest: ids(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, roleBodyLimit)).Decode(&req.RoleChange); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"name": "Approver"} or {"description": "…"}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
	m.Handle("DELETE /api/v1/organizations/{id}/people-roles/{role}", httptransport.NewServer(
		eps.DeleteWorkflowRole,
		func(_ context.Context, r *http.Request) (any, error) { return ids(r), nil },
		common.EncodeResponse,
		options...,
	))
	m.Handle("PUT /api/v1/organizations/{id}/people/{person}/roles", httptransport.NewServer(
		eps.SetPersonRoles,
		func(_ context.Context, r *http.Request) (any, error) {
			req := participant.SetPersonRolesRequest{WorkflowRoleRequest: ids(r)}
			if err := json.NewDecoder(io.LimitReader(r.Body, roleBodyLimit)).Decode(&req); err != nil {
				return nil, apierr.Invalidf(`the body must be JSON like {"roles": ["Approver", "Buyer"]}: %v`, err)
			}
			return req, nil
		},
		common.EncodeResponse,
		options...,
	))
}
