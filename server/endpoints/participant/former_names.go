package participant

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
)

// ForgetFormerNameRequest lets one of a unit's or a person's former names
// go. Kind says which the request's ids name.
type ForgetFormerNameRequest struct {
	OrganizationGroupRequest
	Kind string `json:"-"`
	Name string `json:"-"`
}

// MakeForgetFormerNameEndpoint lets a former name go, so processes naming it
// reach nobody and someone else can be given it.
func MakeForgetFormerNameEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(ForgetFormerNameRequest)
		if !ok {
			return nil, fmt.Errorf("participant: expected a ForgetFormerNameRequest, got %T", request)
		}
		unit := req.Kind == entities.FormerNameGroup
		organizationID, groupID, personID, err := req.ids(unit, !unit)
		if err != nil {
			return OrganizationGroupMemberResponse{Err: err}, nil
		}
		owner := personID
		if unit {
			owner = groupID
		}
		return OrganizationGroupMemberResponse{Err: s.ForgetFormerName(ctx, organizationID, owner, req.Kind, req.Name)}, nil
	}
}
