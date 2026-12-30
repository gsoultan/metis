package impl

import (
	"context"
	"errors"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
)

// errNoOrganizationRetention is what every method of a facade built without
// the organization retention service answers.
var errNoOrganizationRetention = errors.New("organizations' retention periods are unavailable: this server was wired without them")

// unavailableOrganizationRetention is the Null Object for a facade built
// without the organization retention service.
type unavailableOrganizationRetention struct{}

// NewUnavailableOrganizationRetentionService returns a service that refuses
// every call, for a facade built without the real one.
func NewUnavailableOrganizationRetentionService() contracts.OrganizationRetentionService {
	return unavailableOrganizationRetention{}
}

func (unavailableOrganizationRetention) SetOrganizationRetention(context.Context, entities.RetentionKind, *int, string) (entities.OrganizationRetention, error) {
	return entities.OrganizationRetention{}, errNoOrganizationRetention
}

func (unavailableOrganizationRetention) OrganizationRetention(context.Context) ([]entities.RetentionSetting, error) {
	return nil, errNoOrganizationRetention
}

func (unavailableOrganizationRetention) OrganizationRetentionHistory(context.Context, entities.RetentionKind) ([]entities.OrganizationRetention, error) {
	return nil, errNoOrganizationRetention
}
