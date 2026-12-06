// Package platformteam is the platform team's endpoints: the owner and the
// super administrators who run the installation above every organization.
package platformteam

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
)

// Endpoints read and change the platform team.
type Endpoints struct {
	// Standing is what the signed-in account is on the platform. Any
	// signed-in account may ask.
	Standing endpoint.Endpoint

	ListTeam      endpoint.Endpoint
	AddSuperAdmin endpoint.Endpoint
	// CreateSuperAdmin makes a new Global account on the team.
	CreateSuperAdmin endpoint.Endpoint
	RemoveSuperAdmin endpoint.Endpoint

	OfferOwnership    endpoint.Endpoint
	WithdrawOwnership endpoint.Endpoint
	// AcceptOwnership is taken up by the account the offer was made to.
	AcceptOwnership endpoint.Endpoint

	ListPlatformOrganizations endpoint.Endpoint
	SuspendOrganization       endpoint.Endpoint
	ReactivateOrganization    endpoint.Endpoint
	// CreatePlatformOrganization makes an organization with its first
	// administrator; the caller does not join it.
	CreatePlatformOrganization   endpoint.Endpoint
	AddOrganizationAdministrator endpoint.Endpoint
	// Overview is the team's landing page.
	Overview endpoint.Endpoint
	// DeletePlatformOrganization deletes a suspended organization whose
	// name the caller typed.
	DeletePlatformOrganization endpoint.Endpoint

	ListMyAssignments           endpoint.Endpoint
	AssignToOrganization        endpoint.Endpoint
	EndAssignment               endpoint.Endpoint
	ListOrganizationAssignments endpoint.Endpoint
	// ListPlatformAccess is for the organization's administrators: who of the
	// team was let into their organization.
	ListPlatformAccess endpoint.Endpoint
}

// AssignmentRequest assigns the caller to an organization.
type AssignmentRequest struct {
	OrganizationID string `json:"-"`
	Role           string `json:"role"`
	Reason         string `json:"reason"`
	// Days is how long it lasts; 0 is the usual seven.
	Days int `json:"days,omitempty"`
}

// AssignmentResponse is the assignment made.
type AssignmentResponse struct {
	entities.PlatformAssignment
	Err error `json:"err,omitzero"`
}

func (r AssignmentResponse) Failed() error { return r.Err }

// AssignmentsResponse is a list of assignments.
type AssignmentsResponse struct {
	Assignments []entities.PlatformAssignment `json:"assignments"`
	Err         error                         `json:"err,omitzero"`
}

func (r AssignmentsResponse) Failed() error { return r.Err }

// OrganizationRequest names one organization and, to suspend it, why.
type OrganizationRequest struct {
	OrganizationID string `json:"-"`
	Reason         string `json:"reason"`
}

// OrganizationsResponse is every organization, as the platform team sees it.
type OrganizationsResponse struct {
	Organizations []entities.PlatformOrganization `json:"organizations"`
	Err           error                           `json:"err,omitzero"`
}

func (r OrganizationsResponse) Failed() error { return r.Err }

// AdministratorRequest is who becomes an organization's administrator: an
// account that exists, by its id, or a new one.
type AdministratorRequest struct {
	AccountID   string `json:"account_id,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Email       string `json:"email,omitempty"`
	Password    string `json:"password,omitempty"`
}

// NewOrganizationRequest is a new organization and its first administrator.
type NewOrganizationRequest struct {
	Name          string               `json:"name"`
	Description   string               `json:"description,omitempty"`
	Administrator AdministratorRequest `json:"administrator"`
}

// NewOrganizationResponse names the organization made and its administrator.
type NewOrganizationResponse struct {
	Organization    entities.Organization `json:"organization,omitzero"`
	AdministratorID uuid.UUID             `json:"administrator_id,omitzero"`
	Err             error                 `json:"err,omitzero"`
}

func (r NewOrganizationResponse) Failed() error { return r.Err }

// AddAdministratorRequest makes an account an organization's administrator.
type AddAdministratorRequest struct {
	OrganizationID string `json:"-"`
	AdministratorRequest
}

// DeleteOrganizationRequest names the organization to delete, and its name as
// the caller typed it.
type DeleteOrganizationRequest struct {
	OrganizationID string `json:"-"`
	ConfirmName    string `json:"confirm_name"`
}

// OverviewResponse is the team's landing page.
type OverviewResponse struct {
	entities.PlatformOverview
	Err error `json:"err,omitzero"`
}

func (r OverviewResponse) Failed() error { return r.Err }

// AccountRequest names one account by its id.
type AccountRequest struct {
	AccountID string `json:"account_id"`
}

// NewAccountRequest is a new account for the team, in no organization.
type NewAccountRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name,omitempty"`
	Email       string `json:"email,omitempty"`
	Password    string `json:"password"`
}

// CreatedResponse names the account made.
type CreatedResponse struct {
	AccountID uuid.UUID `json:"account_id,omitzero"`
	Err       error     `json:"err,omitzero"`
}

func (r CreatedResponse) Failed() error { return r.Err }

// StandingResponse is the signed-in account's place on the platform.
type StandingResponse struct {
	entities.PlatformStanding
	Err error `json:"err,omitzero"`
}

func (r StandingResponse) Failed() error { return r.Err }

// TeamResponse is the whole team, the owner first.
type TeamResponse struct {
	Members []entities.PlatformTeamMember `json:"members"`
	Err     error                         `json:"err,omitzero"`
}

func (r TeamResponse) Failed() error { return r.Err }

// DoneResponse says whether the change was made.
type DoneResponse struct {
	Err error `json:"err,omitzero"`
}

func (r DoneResponse) Failed() error { return r.Err }

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	return Endpoints{
		Standing: func(ctx context.Context, _ any) (any, error) {
			standing, err := s.PlatformStanding(ctx)
			return StandingResponse{PlatformStanding: standing, Err: err}, nil
		},
		ListTeam: func(ctx context.Context, _ any) (any, error) {
			members, err := s.ListPlatformTeam(ctx)
			if err != nil {
				return TeamResponse{Err: err}, nil
			}
			return TeamResponse{Members: members}, nil
		},
		AddSuperAdmin: func(ctx context.Context, request any) (any, error) {
			id, err := accountOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.AddSuperAdmin(ctx, id)}, nil
		},
		CreateSuperAdmin: func(ctx context.Context, request any) (any, error) {
			req, ok := request.(NewAccountRequest)
			if !ok {
				return nil, fmt.Errorf("platformteam: expected a NewAccountRequest, got %T", request)
			}
			id, err := s.CreateSuperAdmin(ctx, entities.User{
				Username: req.Username, DisplayName: req.DisplayName, Email: req.Email,
			}, req.Password)
			return CreatedResponse{AccountID: id, Err: err}, nil
		},
		RemoveSuperAdmin: func(ctx context.Context, request any) (any, error) {
			id, err := accountOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.RemoveSuperAdmin(ctx, id)}, nil
		},
		OfferOwnership: func(ctx context.Context, request any) (any, error) {
			id, err := accountOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.OfferPlatformOwnership(ctx, id)}, nil
		},
		WithdrawOwnership: func(ctx context.Context, _ any) (any, error) {
			return DoneResponse{Err: s.WithdrawPlatformOwnershipOffer(ctx)}, nil
		},
		AcceptOwnership: func(ctx context.Context, _ any) (any, error) {
			return DoneResponse{Err: s.AcceptPlatformOwnership(ctx)}, nil
		},
		ListPlatformOrganizations: func(ctx context.Context, _ any) (any, error) {
			orgs, err := s.ListPlatformOrganizations(ctx)
			if err != nil {
				return OrganizationsResponse{Err: err}, nil
			}
			return OrganizationsResponse{Organizations: orgs}, nil
		},
		SuspendOrganization: func(ctx context.Context, request any) (any, error) {
			id, reason, err := organizationOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.SuspendOrganization(ctx, id, reason)}, nil
		},
		ReactivateOrganization: func(ctx context.Context, request any) (any, error) {
			id, _, err := organizationOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.ReactivateOrganization(ctx, id)}, nil
		},
		CreatePlatformOrganization: func(ctx context.Context, request any) (any, error) {
			req, ok := request.(NewOrganizationRequest)
			if !ok {
				return nil, fmt.Errorf("platformteam: expected a NewOrganizationRequest, got %T", request)
			}
			admin, err := administratorOf(req.Administrator)
			if err != nil {
				return NewOrganizationResponse{Err: err}, nil
			}
			org, account, err := s.CreatePlatformOrganization(ctx, req.Name, req.Description, admin)
			if err != nil {
				return NewOrganizationResponse{Err: err}, nil
			}
			return NewOrganizationResponse{Organization: org, AdministratorID: account}, nil
		},
		AddOrganizationAdministrator: func(ctx context.Context, request any) (any, error) {
			req, ok := request.(AddAdministratorRequest)
			if !ok {
				return nil, fmt.Errorf("platformteam: expected an AddAdministratorRequest, got %T", request)
			}
			id, err := organizationID(req.OrganizationID)
			if err != nil {
				return CreatedResponse{Err: err}, nil
			}
			admin, err := administratorOf(req.AdministratorRequest)
			if err != nil {
				return CreatedResponse{Err: err}, nil
			}
			account, err := s.AddOrganizationAdministrator(ctx, id, admin)
			return CreatedResponse{AccountID: account, Err: err}, nil
		},
		DeletePlatformOrganization: func(ctx context.Context, request any) (any, error) {
			req, ok := request.(DeleteOrganizationRequest)
			if !ok {
				return nil, fmt.Errorf("platformteam: expected a DeleteOrganizationRequest, got %T", request)
			}
			id, err := organizationID(req.OrganizationID)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.DeletePlatformOrganization(ctx, id, req.ConfirmName)}, nil
		},
		Overview: func(ctx context.Context, _ any) (any, error) {
			overview, err := s.PlatformOverview(ctx)
			return OverviewResponse{PlatformOverview: overview, Err: err}, nil
		},
		ListMyAssignments: func(ctx context.Context, _ any) (any, error) {
			return assignmentsOf(s.ListMyAssignments(ctx))
		},
		AssignToOrganization: func(ctx context.Context, request any) (any, error) {
			req, ok := request.(AssignmentRequest)
			if !ok {
				return nil, fmt.Errorf("platformteam: expected an AssignmentRequest, got %T", request)
			}
			id, err := organizationID(req.OrganizationID)
			if err != nil {
				return AssignmentResponse{Err: err}, nil
			}
			made, err := s.AssignToOrganization(ctx, id, req.Role, req.Reason, req.Days)
			return AssignmentResponse{PlatformAssignment: made, Err: err}, nil
		},
		EndAssignment: func(ctx context.Context, request any) (any, error) {
			id, _, err := organizationOf(request)
			if err != nil {
				return DoneResponse{Err: err}, nil
			}
			return DoneResponse{Err: s.EndAssignment(ctx, id)}, nil
		},
		ListOrganizationAssignments: func(ctx context.Context, request any) (any, error) {
			id, _, err := organizationOf(request)
			if err != nil {
				return AssignmentsResponse{Err: err}, nil
			}
			return assignmentsOf(s.ListOrganizationAssignments(ctx, id))
		},
		ListPlatformAccess: func(ctx context.Context, _ any) (any, error) {
			return assignmentsOf(s.ListPlatformAccess(ctx))
		},
	}
}

func accountOf(request any) (uuid.UUID, error) {
	req, ok := request.(AccountRequest)
	if !ok {
		return uuid.Nil, fmt.Errorf("platformteam: expected an AccountRequest, got %T", request)
	}
	id, err := uuid.Parse(req.AccountID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apierr.Invalidf("%q is not an account id", req.AccountID)
	}
	return id, nil
}

// administratorOf reads who is to be an administrator: an existing account
// by its id, or the new account's details, never both.
func administratorOf(req AdministratorRequest) (entities.OrganizationAdministrator, error) {
	admin := entities.OrganizationAdministrator{
		Username: req.Username, DisplayName: req.DisplayName, Email: req.Email, Password: req.Password,
	}
	if req.AccountID == "" {
		return admin, nil
	}
	if req.Username != "" || req.Password != "" || req.DisplayName != "" || req.Email != "" {
		return admin, apierr.Invalidf("name an account that exists, or describe a new one, not both")
	}
	id, err := uuid.Parse(req.AccountID)
	if err != nil || id == uuid.Nil {
		return admin, apierr.Invalidf("%q is not an account id", req.AccountID)
	}
	admin.AccountID = id
	return admin, nil
}

func organizationOf(request any) (uuid.UUID, string, error) {
	req, ok := request.(OrganizationRequest)
	if !ok {
		return uuid.Nil, "", fmt.Errorf("platformteam: expected an OrganizationRequest, got %T", request)
	}
	id, err := organizationID(req.OrganizationID)
	return id, req.Reason, err
}

func organizationID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apierr.Invalidf("%q is not an organization id", raw)
	}
	return id, nil
}

func assignmentsOf(list []entities.PlatformAssignment, err error) (any, error) {
	if err != nil {
		return AssignmentsResponse{Err: err}, nil
	}
	if list == nil {
		list = []entities.PlatformAssignment{}
	}
	return AssignmentsResponse{Assignments: list}, nil
}
