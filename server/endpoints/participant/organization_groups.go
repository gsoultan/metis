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

// OrganizationGroupRequest names an organization, and for the requests that
// need them one of its groups and one of its people.
type OrganizationGroupRequest struct {
	OrganizationID string `json:"-"`
	GroupID        string `json:"-"`
	PersonID       string `json:"-"`
}

// ids parses the identifiers the request needs: the organization always,
// the group and person when wanted.
func (r OrganizationGroupRequest) ids(group, person bool) (organizationID, groupID, personID uuid.UUID, err error) {
	if organizationID, err = uuid.Parse(r.OrganizationID); err != nil {
		return organizationID, groupID, personID, apierr.Invalidf("organization id %q is not a valid identifier: %v", r.OrganizationID, err)
	}
	if group {
		if groupID, err = uuid.Parse(r.GroupID); err != nil {
			return organizationID, groupID, personID, apierr.Invalidf("group id %q is not a valid identifier: %v", r.GroupID, err)
		}
	}
	if person {
		if personID, err = uuid.Parse(r.PersonID); err != nil {
			return organizationID, groupID, personID, apierr.Invalidf("person id %q is not a valid identifier: %v", r.PersonID, err)
		}
	}
	return organizationID, groupID, personID, nil
}

type ListOrganizationGroupsResponse struct {
	Groups []entities.OrganizationGroup `json:"groups"`
	Err    error                        `json:"err,omitzero"`
}

func (r ListOrganizationGroupsResponse) Failed() error { return r.Err }

type OrganizationGroupMembersResponse struct {
	Members []entities.GroupMember `json:"members"`
	Err     error                  `json:"err,omitzero"`
}

func (r OrganizationGroupMembersResponse) Failed() error { return r.Err }

// ChangeOrganizationGroupRequest moves a group or sets its kind.
type ChangeOrganizationGroupRequest struct {
	OrganizationGroupRequest
	entities.GroupChange
}

type ChangeOrganizationGroupResponse struct {
	Group entities.OrganizationGroup `json:"group"`
	Err   error                      `json:"err,omitzero"`
}

func (r ChangeOrganizationGroupResponse) Failed() error { return r.Err }

// SetOrganizationGroupMemberRequest puts a person in a group.
type SetOrganizationGroupMemberRequest struct {
	OrganizationGroupRequest
	Role string `json:"role"`
	Main bool   `json:"main"`
}

type OrganizationGroupMemberResponse struct {
	Err error `json:"err,omitzero"`
}

func (r OrganizationGroupMemberResponse) Failed() error { return r.Err }

// MakeListOrganizationGroupsEndpoint lists an organization's groups.
func MakeListOrganizationGroupsEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return ListOrganizationGroupsResponse{Err: err}, nil
		}
		groups, err := s.ListOrganizationGroups(ctx, organizationID)
		return ListOrganizationGroupsResponse{Groups: groups, Err: err}, nil
	}
}

// MakeOrganizationGroupMembersEndpoint lists the people in one group.
func MakeOrganizationGroupMembersEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, groupID, _, err := req.ids(true, false)
		if err != nil {
			return OrganizationGroupMembersResponse{Err: err}, nil
		}
		members, err := s.OrganizationGroupMembers(ctx, organizationID, groupID)
		return OrganizationGroupMembersResponse{Members: members, Err: err}, nil
	}
}

// MakeChangeOrganizationGroupEndpoint moves a group or sets its kind.
func MakeChangeOrganizationGroupEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ChangeOrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ChangeOrganizationGroupRequest, got %T", request)
		}
		organizationID, groupID, _, err := req.ids(true, false)
		if err != nil {
			return ChangeOrganizationGroupResponse{Err: err}, nil
		}
		group, err := s.ChangeOrganizationGroup(ctx, organizationID, groupID, req.GroupChange)
		return ChangeOrganizationGroupResponse{Group: group, Err: err}, nil
	}
}

// MakeSetOrganizationGroupMemberEndpoint puts a person in a group as a
// member or a head.
func MakeSetOrganizationGroupMemberEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetOrganizationGroupMemberRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a SetOrganizationGroupMemberRequest, got %T", request)
		}
		organizationID, groupID, personID, err := req.ids(true, true)
		if err != nil {
			return OrganizationGroupMemberResponse{Err: err}, nil
		}
		return OrganizationGroupMemberResponse{Err: s.SetOrganizationGroupMember(ctx, organizationID, groupID, personID, req.Role, req.Main)}, nil
	}
}

// MakeRemoveOrganizationGroupMemberEndpoint takes a person out of a group.
func MakeRemoveOrganizationGroupMemberEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, groupID, personID, err := req.ids(true, true)
		if err != nil {
			return OrganizationGroupMemberResponse{Err: err}, nil
		}
		return OrganizationGroupMemberResponse{Err: s.RemoveOrganizationGroupMember(ctx, organizationID, groupID, personID)}, nil
	}
}
