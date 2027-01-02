package impl

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/internal/pkg/retention"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/repositories"
)

// organizationRetentionHistoryLimit bounds the changes to one kind a read
// returns, newest first.
const organizationRetentionHistoryLimit = 1000

// organizationRetentionService sets and reads the periods an organization
// gives its data.
type organizationRetentionService struct {
	repo repositories.Repository
	now  func() time.Time
}

// NewOrganizationRetentionService returns the service that sets and reads
// organizations' retention periods.
func NewOrganizationRetentionService(repo repositories.Repository) contracts.OrganizationRetentionService {
	return &organizationRetentionService{repo: repo, now: time.Now}
}

// SetOrganizationRetention records a change to one kind's period.
//
// A change that would remove rows sooner than the period in force now waits
// entities.RetentionShorteningDelay, so a mistaken change can be undone, by
// setting the period again, before the sweep acts on it. Any other change
// applies at once.
func (s *organizationRetentionService) SetOrganizationRetention(ctx context.Context, kind entities.RetentionKind, days *int, reason string) (entities.OrganizationRetention, error) {
	caller, organization, err := s.administrator(ctx)
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	floor, err := retentionFloor(kind)
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	if days != nil && *days != 0 && (*days < floor || *days > entities.MaxRetentionPeriodDays) {
		return entities.OrganizationRetention{}, apierr.Invalidf(
			"this period is a whole number of days from %d to %d, 0 to keep for ever, or null to follow the installation's setting",
			floor, entities.MaxRetentionPeriodDays)
	}
	reason, err = periodReason(reason)
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	current, err := s.inForce(ctx, organization, kind)
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	now := s.now().UTC()
	effective := now
	installation := installationRetentionDays(kind)
	if removesSooner(periodOrInstallation(days, installation), periodOrInstallation(daysOf(current), installation)) {
		effective = now.Add(entities.RetentionShorteningDelay)
	}
	set, err := s.repo.OrganizationRetention().Set(ctx, entities.OrganizationRetention{
		Organization: &entities.Organization{ID: organization},
		Kind:         kind,
		Days:         days,
		EffectiveAt:  effective,
		Reason:       reason,
		SetBy:        caller.Username,
		SetByID:      caller.ID,
	})
	if err != nil {
		return entities.OrganizationRetention{}, err
	}
	log.Info().Str("organization", organization.String()).Str("kind", string(kind)).Str("by", caller.Username).
		Time("effective_at", effective).Msg("An organization's retention period was changed")
	return set, nil
}

// OrganizationRetention reads every kind's history once and says what is in
// force and what waits.
func (s *organizationRetentionService) OrganizationRetention(ctx context.Context) ([]entities.RetentionSetting, error) {
	_, organization, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	settings := make([]entities.RetentionSetting, 0, len(entities.RetentionKinds))
	for _, kind := range entities.RetentionKinds {
		history, err := s.repo.OrganizationRetention().History(ctx, organization, kind, organizationRetentionHistoryLimit)
		if err != nil {
			return nil, err
		}
		floor, _ := entities.RetentionFloorDays(kind)
		setting := entities.RetentionSetting{Kind: kind, InstallationDays: installationRetentionDays(kind), FloorDays: floor}
		setting.InForce, setting.Waiting = splitRetentionHistory(history, now)
		settings = append(settings, setting)
	}
	return settings, nil
}

func (s *organizationRetentionService) OrganizationRetentionHistory(ctx context.Context, kind entities.RetentionKind) ([]entities.OrganizationRetention, error) {
	_, organization, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := retentionFloor(kind); err != nil {
		return nil, err
	}
	return s.repo.OrganizationRetention().History(ctx, organization, kind, organizationRetentionHistoryLimit)
}

// administrator is the signed-in administrator of the acting organization,
// or why not.
func (s *organizationRetentionService) administrator(ctx context.Context) (*entities.User, uuid.UUID, error) {
	caller, organization, err := s.reader(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if !administers(*caller, organization) {
		return nil, uuid.Nil, apierr.Forbiddenf("only an administrator of the organization can change how long it keeps its data")
	}
	if caller.ID == uuid.Nil {
		return nil, uuid.Nil, apierr.Forbiddenf("a retention period records the account that set it, and this request carries none")
	}
	return caller, organization, nil
}

// reader is the signed-in caller and the organization they act in.
func (s *organizationRetentionService) reader(ctx context.Context) (*entities.User, uuid.UUID, error) {
	caller := signedIn(ctx)
	organization := entities.ActingOrganization(ctx)
	if caller == nil || caller.Username == "" || organization == uuid.Nil {
		return nil, uuid.Nil, apierr.Forbiddenf("sign in to an organization to read or change how long it keeps its data")
	}
	return caller, organization, nil
}

// inForce is the organization's change in force for kind now, or nil.
func (s *organizationRetentionService) inForce(ctx context.Context, organization uuid.UUID, kind entities.RetentionKind) (*entities.OrganizationRetention, error) {
	history, err := s.repo.OrganizationRetention().History(ctx, organization, kind, organizationRetentionHistoryLimit)
	if err != nil {
		return nil, err
	}
	current, _ := splitRetentionHistory(history, s.now())
	return current, nil
}

// splitRetentionHistory finds, in a kind's changes newest first, the change
// in force at now and a newer one still waiting. A change that returned the
// kind to the installation is not in force: nil says the installation's
// setting applies.
func splitRetentionHistory(history []entities.OrganizationRetention, now time.Time) (inForce, waiting *entities.OrganizationRetention) {
	i := slices.IndexFunc(history, func(c entities.OrganizationRetention) bool { return !c.EffectiveAt.After(now) })
	if i != 0 && len(history) > 0 {
		waiting = &history[0]
	}
	if i >= 0 && history[i].Days != nil {
		inForce = &history[i]
	}
	return inForce, waiting
}

func retentionFloor(kind entities.RetentionKind) (int, error) {
	floor, ok := entities.RetentionFloorDays(kind)
	if !ok {
		return 0, apierr.Invalidf("there is no kind of data called %q", kind)
	}
	return floor, nil
}

// installationRetentionDays is the installation's period for kind, 0
// keeping for ever.
func installationRetentionDays(kind entities.RetentionKind) int {
	switch kind {
	case entities.RetentionFinishedInstances:
		return retention.DaysOr(retention.EnvFinishedInstancesDays, retention.DefaultArchiveAfterDays)
	case entities.RetentionCompletedJobs:
		return retention.DaysOr(retention.EnvCompletedJobsDays, retention.DefaultCompletedJobsDays)
	case entities.RetentionReadNotifications:
		return retention.DaysOr(retention.EnvReadNotificationsDays, retention.DefaultReadNotificationsDays)
	case entities.RetentionUnreadNotifications:
		return retention.DaysOr(retention.EnvUnreadNotificationsDays, retention.DefaultUnreadNotificationsDays)
	case entities.RetentionVariableSnapshots:
		return retention.Days(retention.EnvVariableSnapshotsDays)
	case entities.RetentionArchivedInstances:
		return retention.Days(retention.EnvArchiveDays)
	}
	// The archived audit log has no installation setting: it is kept until
	// an organization says otherwise.
	return 0
}

func daysOf(change *entities.OrganizationRetention) *int {
	if change == nil {
		return nil
	}
	return change.Days
}

// periodOrInstallation is days, or the installation's where days is nil.
func periodOrInstallation(days *int, installation int) int {
	if days == nil {
		return installation
	}
	return *days
}

// removesSooner says whether a period of next days would remove rows sooner
// than one of current days. 0 keeps for ever, so it is the longest.
func removesSooner(next, current int) bool {
	switch {
	case next == 0:
		return false
	case current == 0:
		return true
	}
	return next < current
}
