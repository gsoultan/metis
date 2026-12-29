package participant

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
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
	entities.Position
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
		return OrganizationGroupMemberResponse{Err: s.SetOrganizationGroupMember(ctx, organizationID, groupID, personID, req.Position)}, nil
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

// ListOrganizationPeopleRequest asks for one page of an organization's
// people.
type ListOrganizationPeopleRequest struct {
	OrganizationGroupRequest
	Search   string `json:"-"`
	Page     int    `json:"-"`
	PageSize int    `json:"-"`
}

type ListOrganizationPeopleResponse struct {
	People []entities.OrganizationPerson `json:"people"`
	PageInfo
	Err error `json:"err,omitzero"`
}

func (r ListOrganizationPeopleResponse) Failed() error { return r.Err }

// MakeListOrganizationPeopleEndpoint lists one page of an organization's
// people with the groups each is in.
func MakeListOrganizationPeopleEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ListOrganizationPeopleRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ListOrganizationPeopleRequest, got %T", request)
		}
		empty := ListOrganizationPeopleResponse{People: []entities.OrganizationPerson{}}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			empty.Err = err
			return empty, nil
		}
		if utf8.RuneCountInString(req.Search) > maxSearchLength {
			empty.Err = apierr.Invalidf("a search is at most %d characters", maxSearchLength)
			return empty, nil
		}
		page, err := s.PageOrganizationPeople(ctx, organizationID, req.Search, repocontracts.Pagination{Page: req.Page, PageSize: req.PageSize})
		if err != nil {
			empty.Err = err
			return empty, nil
		}
		return ListOrganizationPeopleResponse{
			People: redactOrganizationPeople(ctx, s, organizationID, page.Items),
			PageInfo: PageInfo{
				Total: page.Total, Page: page.Page, PageSize: page.PageSize,
				HasMore: page.HasMore(),
			},
		}, nil
	}
}

type FindDuplicatePeopleResponse struct {
	Duplicates []entities.DuplicatePeople `json:"duplicates"`
	Err        error                      `json:"err,omitzero"`
}

func (r FindDuplicatePeopleResponse) Failed() error { return r.Err }

// MakeFindDuplicatePeopleEndpoint lists the sets of an organization's person
// records that are probably one person.
func MakeFindDuplicatePeopleEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return FindDuplicatePeopleResponse{Duplicates: []entities.DuplicatePeople{}, Err: err}, nil
		}
		duplicates, err := s.FindDuplicatePeople(ctx, organizationID)
		if duplicates == nil {
			duplicates = []entities.DuplicatePeople{}
		}
		return FindDuplicatePeopleResponse{Duplicates: duplicates, Err: err}, nil
	}
}

// MakeDeleteOrganizationPersonEndpoint removes a person from the
// organization.
func MakeDeleteOrganizationPersonEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, _, personID, err := req.ids(false, true)
		if err != nil {
			return OrganizationGroupMemberResponse{Err: err}, nil
		}
		return OrganizationGroupMemberResponse{Err: s.DeleteOrganizationPerson(ctx, organizationID, personID)}, nil
	}
}

// MakeUnlinkSharedPersonEndpoint forgets the organization's own id and email
// for somebody another organization shares with it.
func MakeUnlinkSharedPersonEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, _, personID, err := req.ids(false, true)
		if err != nil {
			return OrganizationGroupMemberResponse{Err: err}, nil
		}
		return OrganizationGroupMemberResponse{Err: s.UnlinkSharedPerson(ctx, organizationID, personID)}, nil
	}
}

// CreateOrganizationGroupRequest makes a group for the organization.
type CreateOrganizationGroupRequest struct {
	OrganizationGroupRequest
	entities.NewGroup
}

// MakeCreateOrganizationGroupEndpoint makes a group that belongs to the
// organization and no one project. The reply is shaped as a change's is.
func MakeCreateOrganizationGroupEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(CreateOrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a CreateOrganizationGroupRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return ChangeOrganizationGroupResponse{Err: err}, nil
		}
		group, err := s.CreateOrganizationGroup(ctx, organizationID, req.NewGroup)
		return ChangeOrganizationGroupResponse{Group: group, Err: err}, nil
	}
}

// MakeDeleteOrganizationGroupEndpoint removes one of the organization's
// groups.
func MakeDeleteOrganizationGroupEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(OrganizationGroupRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected an OrganizationGroupRequest, got %T", request)
		}
		organizationID, groupID, _, err := req.ids(true, false)
		if err != nil {
			return OrganizationGroupMemberResponse{Err: err}, nil
		}
		return OrganizationGroupMemberResponse{Err: s.DeleteOrganizationGroup(ctx, organizationID, groupID)}, nil
	}
}

// MergeOrganizationPeopleRequest folds records that are one person into one.
type MergeOrganizationPeopleRequest struct {
	OrganizationGroupRequest
	entities.PeopleMerge
	DryRun bool `json:"-"`
}

type MergeOrganizationPeopleResponse struct {
	entities.PeopleMergeResult
	Err error `json:"err,omitzero"`
}

func (r MergeOrganizationPeopleResponse) Failed() error { return r.Err }

// MakeMergeOrganizationPeopleEndpoint merges people, or says what merging
// them would do.
func MakeMergeOrganizationPeopleEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(MergeOrganizationPeopleRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a MergeOrganizationPeopleRequest, got %T", request)
		}
		organizationID, _, _, err := req.ids(false, false)
		if err != nil {
			return MergeOrganizationPeopleResponse{Err: err}, nil
		}
		result, err := s.MergeOrganizationPeople(ctx, organizationID, req.PeopleMerge, req.DryRun)
		return MergeOrganizationPeopleResponse{PeopleMergeResult: result, Err: err}, nil
	}
}
