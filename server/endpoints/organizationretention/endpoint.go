package organizationretention

import (
	"context"
	"fmt"

	"github.com/go-kit/kit/endpoint"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services"
)

// Endpoints set and read how long an organization keeps each kind of data.
type Endpoints struct {
	SetOrganizationRetention     endpoint.Endpoint
	ListOrganizationRetention    endpoint.Endpoint
	OrganizationRetentionHistory endpoint.Endpoint
}

func MakeEndpoints(s services.ServiceFacade) Endpoints {
	return Endpoints{
		SetOrganizationRetention:     makeSetEndpoint(s),
		ListOrganizationRetention:    makeListEndpoint(s),
		OrganizationRetentionHistory: makeHistoryEndpoint(s),
	}
}

func makeSetEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(SetRequest)
		if !ok {
			return nil, fmt.Errorf("organization retention: expected a SetRequest, got %T", request)
		}
		change, err := s.SetOrganizationRetention(ctx, entities.RetentionKind(req.Kind), req.Days, req.Reason)
		if err != nil {
			return SetResponse{Err: err}, nil
		}
		view := ChangeViewOf(change)
		return SetResponse{Change: &view}, nil
	}
}

func makeListEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		if _, ok := request.(ListRequest); !ok {
			return nil, fmt.Errorf("organization retention: expected a ListRequest, got %T", request)
		}
		settings, err := s.OrganizationRetention(ctx)
		if err != nil {
			return ListResponse{Err: err}, nil
		}
		views := make([]SettingView, 0, len(settings))
		for _, setting := range settings {
			views = append(views, settingViewOf(setting))
		}
		return ListResponse{Settings: views}, nil
	}
}

func makeHistoryEndpoint(s services.ServiceFacade) endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req, ok := request.(HistoryRequest)
		if !ok {
			return nil, fmt.Errorf("organization retention: expected a HistoryRequest, got %T", request)
		}
		changes, err := s.OrganizationRetentionHistory(ctx, entities.RetentionKind(req.Kind))
		if err != nil {
			return HistoryResponse{Err: err}, nil
		}
		views := make([]ChangeView, 0, len(changes))
		for _, change := range changes {
			views = append(views, ChangeViewOf(change))
		}
		return HistoryResponse{Changes: views}, nil
	}
}
