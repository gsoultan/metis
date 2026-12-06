package impl

import (
	"context"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	repocontracts "github.com/gsoultan/metis/server/repositories/contracts"
)

// overview is what the platform team's landing page is read from.
type overview struct {
	repo     repocontracts.PlatformOverviewRepository
	machines repocontracts.MachineRepository
}

// WithOverview lets the platform team read its landing page: the servers, the
// databases, the background work and each organization's use.
func WithOverview(repo repocontracts.PlatformOverviewRepository, machines repocontracts.MachineRepository) PlatformTeamOption {
	return func(s *platformTeamService) { s.overview = &overview{repo: repo, machines: machines} }
}

func (s *platformTeamService) PlatformOverview(ctx context.Context) (entities.PlatformOverview, error) {
	if _, err := s.requireTeam(ctx); err != nil {
		return entities.PlatformOverview{}, err
	}
	if s.overview == nil {
		return entities.PlatformOverview{}, errNoPlatformTeam
	}
	at := s.now().UTC()
	out := entities.PlatformOverview{At: at, Databases: s.overview.repo.Databases(ctx)}
	var err error
	if out.Servers, err = s.overview.machines.List(ctx); err != nil {
		return entities.PlatformOverview{}, err
	}
	if out.Jobs, err = s.overview.repo.Jobs(ctx, at); err != nil {
		return entities.PlatformOverview{}, err
	}
	orgs, err := s.orgs.ListForPlatform(ctx)
	if err != nil {
		return entities.PlatformOverview{}, err
	}
	ids := make([]uuid.UUID, 0, len(orgs))
	for _, o := range orgs {
		ids = append(ids, o.ID)
	}
	usage, err := s.overview.repo.Usage(ctx, ids)
	if err != nil {
		return entities.PlatformOverview{}, err
	}
	out.Organizations = make([]entities.PlatformOrganizationUsage, 0, len(orgs))
	for _, o := range orgs {
		u := usage[o.ID]
		u.ID, u.Name, u.Suspended = o.ID, o.Name, o.Suspended()
		out.Organizations = append(out.Organizations, u)
	}
	if out.Servers == nil {
		out.Servers = []entities.Machine{}
	}
	return out, nil
}
