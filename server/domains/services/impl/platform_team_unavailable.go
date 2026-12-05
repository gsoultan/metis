package impl

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

var errNoPlatformTeam = errors.New("the platform team is not available in this process")

type unavailablePlatformTeam struct{}

// NewUnavailablePlatformTeamService refuses every call, for a facade built
// without a database. The gate it answers refuses everybody the operator does
// not name.
func NewUnavailablePlatformTeamService() PlatformTeam {
	return unavailablePlatformTeam{}
}

func (unavailablePlatformTeam) PlatformRole(context.Context, uuid.UUID) (string, error) {
	return "", errNoPlatformTeam
}

func (unavailablePlatformTeam) PlatformStanding(context.Context) (entities.PlatformStanding, error) {
	return entities.PlatformStanding{}, errNoPlatformTeam
}

func (unavailablePlatformTeam) ListPlatformTeam(context.Context) ([]entities.PlatformTeamMember, error) {
	return nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) AddSuperAdmin(context.Context, uuid.UUID) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) RemoveSuperAdmin(context.Context, uuid.UUID) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) OfferPlatformOwnership(context.Context, uuid.UUID) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) WithdrawPlatformOwnershipOffer(context.Context) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) AcceptPlatformOwnership(context.Context) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) ListPlatformOrganizations(context.Context) ([]entities.PlatformOrganization, error) {
	return nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) SuspendOrganization(context.Context, uuid.UUID, string) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) ReactivateOrganization(context.Context, uuid.UUID) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) AssignToOrganization(context.Context, uuid.UUID, string, string, int) (entities.PlatformAssignment, error) {
	return entities.PlatformAssignment{}, errNoPlatformTeam
}

func (unavailablePlatformTeam) EndAssignment(context.Context, uuid.UUID) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) ListMyAssignments(context.Context) ([]entities.PlatformAssignment, error) {
	return nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) ListOrganizationAssignments(context.Context, uuid.UUID) ([]entities.PlatformAssignment, error) {
	return nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) ListPlatformAccess(context.Context) ([]entities.PlatformAssignment, error) {
	return nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) CreateSuperAdmin(context.Context, entities.User, string) (uuid.UUID, error) {
	return uuid.Nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) CreatePlatformOrganization(context.Context, string, string,
	entities.OrganizationAdministrator) (entities.Organization, uuid.UUID, error) {
	return entities.Organization{}, uuid.Nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) AddOrganizationAdministrator(context.Context, uuid.UUID,
	entities.OrganizationAdministrator) (uuid.UUID, error) {
	return uuid.Nil, errNoPlatformTeam
}

func (unavailablePlatformTeam) DeletePlatformOrganization(context.Context, uuid.UUID, string) error {
	return errNoPlatformTeam
}

func (unavailablePlatformTeam) PlatformOverview(context.Context) (entities.PlatformOverview, error) {
	return entities.PlatformOverview{}, errNoPlatformTeam
}
