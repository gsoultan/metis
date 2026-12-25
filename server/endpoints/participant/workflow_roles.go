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

// WorkflowRoleRequest names an organization, and for the requests that need
// them one of its roles and one of its people.
type WorkflowRoleRequest struct {
	OrganizationID string `json:"-"`
	RoleID         string `json:"-"`
	PersonID       string `json:"-"`
}

func (r WorkflowRoleRequest) ids(role, person bool) (organizationID, roleID, personID uuid.UUID, err error) {
	if organizationID, err = uuid.Parse(r.OrganizationID); err != nil {
		return organizationID, roleID, personID, apierr.Invalidf("organization id %q is not a valid identifier: %v", r.OrganizationID, err)
	}
	if role {
		if roleID, err = uuid.Parse(r.RoleID); err != nil {
			return organizationID, roleID, personID, apierr.Invalidf("role id %q is not a valid identifier: %v", r.RoleID, err)
		}
	}
	if person {
		if personID, err = uuid.Parse(r.PersonID); err != nil {
			return organizationID, roleID, personID, apierr.Invalidf("person id %q is not a valid identifier: %v", r.PersonID, err)
		}
	}
	return organizationID, roleID, personID, nil
}

// CreateWorkflowRoleRequest makes a role.
type CreateWorkflowRoleRequest struct {
	WorkflowRoleRequest
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ChangeWorkflowRoleRequest renames a role or changes its description.
type ChangeWorkflowRoleRequest struct {
	WorkflowRoleRequest
	entities.RoleChange
}

// SetPersonRolesRequest makes a list of roles the whole of what a person
// holds.
type SetPersonRolesRequest struct {
	WorkflowRoleRequest
	Roles []string `json:"roles"`
}

type ListWorkflowRolesResponse struct {
	Roles []entities.WorkflowRole `json:"roles"`
	Err   error                   `json:"err,omitzero"`
}

func (r ListWorkflowRolesResponse) Failed() error { return r.Err }

type WorkflowRoleResponse struct {
	Role entities.WorkflowRole `json:"role"`
	Err  error                 `json:"err,omitzero"`
}

func (r WorkflowRoleResponse) Failed() error { return r.Err }

type DeleteWorkflowRoleResponse struct {
	Err error `json:"err,omitzero"`
}

func (r DeleteWorkflowRoleResponse) Failed() error { return r.Err }

type SetPersonRolesResponse struct {
	Roles []string `json:"roles"`
	Err   error    `json:"err,omitzero"`
}

func (r SetPersonRolesResponse) Failed() error { return r.Err }

func MakeListWorkflowRolesEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(WorkflowRoleRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a WorkflowRoleRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return ListWorkflowRolesResponse{Roles: []entities.WorkflowRole{}, Err: err}, nil
		}
		roles, err := s.ListWorkflowRoles(ctx, organizationID)
		if roles == nil {
			roles = []entities.WorkflowRole{}
		}
		return ListWorkflowRolesResponse{Roles: roles, Err: err}, nil
	}
}

func MakeCreateWorkflowRoleEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(CreateWorkflowRoleRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a CreateWorkflowRoleRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return WorkflowRoleResponse{Err: err}, nil
		}
		role, err := s.CreateWorkflowRole(ctx, organizationID, req.Name, req.Description)
		return WorkflowRoleResponse{Role: role, Err: err}, nil
	}
}

func MakeChangeWorkflowRoleEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ChangeWorkflowRoleRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ChangeWorkflowRoleRequest, got %T", request)
		}
		organizationID, roleID, _, err := req.ids(true, false)
		if err != nil {
			return WorkflowRoleResponse{Err: err}, nil
		}
		role, err := s.ChangeWorkflowRole(ctx, organizationID, roleID, req.RoleChange)
		return WorkflowRoleResponse{Role: role, Err: err}, nil
	}
}

func MakeDeleteWorkflowRoleEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(WorkflowRoleRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a WorkflowRoleRequest, got %T", request)
		}
		organizationID, roleID, _, err := req.ids(true, false)
		if err != nil {
			return DeleteWorkflowRoleResponse{Err: err}, nil
		}
		return DeleteWorkflowRoleResponse{Err: s.DeleteWorkflowRole(ctx, organizationID, roleID)}, nil
	}
}

func MakeSetPersonRolesEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetPersonRolesRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetPersonRolesRequest, got %T", request)
		}
		organizationID, _, personID, err := req.ids(false, true)
		if err != nil {
			return SetPersonRolesResponse{Roles: []string{}, Err: err}, nil
		}
		roles, err := s.SetPersonRoles(ctx, organizationID, personID, req.Roles)
		if roles == nil {
			roles = []string{}
		}
		return SetPersonRolesResponse{Roles: roles, Err: err}, nil
	}
}
