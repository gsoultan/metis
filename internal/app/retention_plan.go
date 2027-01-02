package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/rs/zerolog/log"
)

// retentionPlan is one pass's periods: the installation's, and the ones the
// organizations set in place of them.
//
// Each sweep an organization can set runs once per period in force: once for
// the organizations that set that period, and once, on the installation's
// period, for every row of the organizations that set none. An organization
// that keeps a kind for ever is left out of every run of it.
type retentionPlan struct {
	jobs          []scopedPeriod
	notifications []scopedNotifications
	// snapshots and archive are scoped by project, auditArchive by
	// organization: each deletes what an organization may keep longer.
	snapshots    []scopedPeriod
	archive      []scopedPeriod
	auditArchive []scopedPeriod
	// instanceProjects is the period of each project whose organization set
	// one for finished instances, 0 keeping them for ever.
	instanceProjects map[uuid.UUID]int
	// projectOrganizations is every project's organization, read when the
	// audit log is archived: its parts are an organization's.
	projectOrganizations map[uuid.UUID]uuid.UUID
}

// scopedPeriod is one run of a sweep: the rows in scope, kept for period.
type scopedPeriod struct {
	scope  entities.RetentionScope
	period time.Duration
}

// scopedNotifications is one run of the notification sweep.
type scopedNotifications struct {
	scope entities.RetentionScope
	keep  optInRetention // its readNotifications and unreadNotifications
}

// loadRetentionPlan reads the organizations' periods in force from the main
// database and makes the pass's plan. It reports false when they could not
// be read: a pass that went on with the installation's periods alone would
// remove what an organization chose to keep longer.
func (a *App) loadRetentionPlan(ctx context.Context, now time.Time, keep optInRetention) (retentionPlan, bool) {
	policy, err := a.repo.OrganizationRetention().InForce(ctx, now)
	if err != nil {
		log.Warn().Err(err).Msg("Could not read the organizations' retention periods; jobs, notifications and finished instances " +
			"are not swept this pass, and the next pass tries again.")
		return retentionPlan{}, false
	}
	organizations := make([]uuid.UUID, 0, len(policy))
	for organization, kinds := range policy {
		if _, notifies := notificationPeriodsOf(kinds); notifies || hasKind(kinds, entities.RetentionFinishedInstances) ||
			hasKind(kinds, entities.RetentionVariableSnapshots) || hasKind(kinds, entities.RetentionArchivedInstances) {
			organizations = append(organizations, organization)
		}
	}
	projects, err := a.repo.OrganizationRetention().ProjectsOf(ctx, organizations)
	if err != nil {
		log.Warn().Err(err).Msg("Could not read the projects of the organizations that set retention periods; jobs, notifications " +
			"and finished instances are not swept this pass, and the next pass tries again.")
		return retentionPlan{}, false
	}
	plan := planRetention(keep, policy, projects)
	if keep.auditMonths > 0 {
		organizations, err := a.repo.OrganizationRetention().OrganizationsOfProjects(ctx)
		if err != nil {
			log.Warn().Err(err).Msg("Could not read the projects' organizations; the audit log is not archived this pass, and the next pass tries again.")
		}
		plan.projectOrganizations = organizations
	}
	return plan, true
}

// planRetention makes the plan from the installation's periods, the
// organizations' and each organization's projects.
func planRetention(keep optInRetention, policy entities.RetentionPolicy, projects map[uuid.UUID][]uuid.UUID) retentionPlan {
	return retentionPlan{
		jobs:          planJobs(keep.finishedJobs, policy),
		notifications: planNotifications(keep, policy, projects),
		snapshots:     planByProject(entities.RetentionVariableSnapshots, keep.variableSnapshots, policy, projects),
		archive:       planByProject(entities.RetentionArchivedInstances, keep.archive, policy, projects),
		// The archived audit log has no installation period: it is deleted
		// only where an organization set one.
		auditArchive:     planByOrganization(entities.RetentionArchivedAudit, 0, policy),
		instanceProjects: planInstances(policy, projects),
	}
}

// planJobs scopes the job sweep by organization, as jobs record it.
func planJobs(installation time.Duration, policy entities.RetentionPolicy) []scopedPeriod {
	return planByOrganization(entities.RetentionCompletedJobs, installation, policy)
}

// planByProject scopes a sweep of kind by project, for rows that record their
// project and not their organization: a run for each period organizations
// set, over their projects, and one on the installation's period for every
// other project.
func planByProject(kind entities.RetentionKind, installation time.Duration, policy entities.RetentionPolicy, projects map[uuid.UUID][]uuid.UUID) []scopedPeriod {
	byDays := map[int][]uuid.UUID{}
	var covered []uuid.UUID
	for organization, kinds := range policy {
		days, ok := kinds[kind]
		if !ok {
			continue
		}
		owned := projects[organization]
		covered = append(covered, owned...)
		if days > 0 && len(owned) > 0 {
			byDays[days] = append(byDays[days], owned...)
		}
	}
	runs := make([]scopedPeriod, 0, len(byDays)+1)
	for days, owned := range byDays {
		runs = append(runs, scopedPeriod{scope: entities.RetentionScope{Only: owned}, period: wholeDays(days)})
	}
	if installation > 0 {
		runs = append(runs, scopedPeriod{scope: entities.RetentionScope{Except: covered}, period: installation})
	}
	return runs
}

// planByOrganization scopes a sweep of kind by organization, for rows that
// record it.
func planByOrganization(kind entities.RetentionKind, installation time.Duration, policy entities.RetentionPolicy) []scopedPeriod {
	byDays := map[int][]uuid.UUID{}
	var set []uuid.UUID
	for organization, kinds := range policy {
		days, ok := kinds[kind]
		if !ok {
			continue
		}
		set = append(set, organization)
		if days > 0 {
			byDays[days] = append(byDays[days], organization)
		}
	}
	runs := make([]scopedPeriod, 0, len(byDays)+1)
	for days, organizations := range byDays {
		runs = append(runs, scopedPeriod{scope: entities.RetentionScope{Only: organizations}, period: wholeDays(days)})
	}
	if installation > 0 {
		runs = append(runs, scopedPeriod{scope: entities.RetentionScope{Except: set}, period: installation})
	}
	return runs
}

// planNotifications scopes the notification sweep by project, as
// notifications record it. An organization that set either period has both
// decided for its projects, the one it did not set being the installation's.
func planNotifications(keep optInRetention, policy entities.RetentionPolicy, projects map[uuid.UUID][]uuid.UUID) []scopedNotifications {
	type pair struct{ read, unread time.Duration }
	byPair := map[pair][]uuid.UUID{}
	var covered []uuid.UUID
	for organization, kinds := range policy {
		periods, set := notificationPeriodsOf(kinds)
		if !set {
			continue
		}
		owned := projects[organization]
		covered = append(covered, owned...)
		p := pair{read: keep.readNotifications, unread: keep.unreadNotifications}
		if days, ok := periods[entities.RetentionReadNotifications]; ok {
			p.read = wholeDays(days)
		}
		if days, ok := periods[entities.RetentionUnreadNotifications]; ok {
			p.unread = wholeDays(days)
		}
		if (p.read > 0 || p.unread > 0) && len(owned) > 0 {
			byPair[p] = append(byPair[p], owned...)
		}
	}
	runs := make([]scopedNotifications, 0, len(byPair)+1)
	for p, owned := range byPair {
		runs = append(runs, scopedNotifications{scope: entities.RetentionScope{Only: owned},
			keep: optInRetention{readNotifications: p.read, unreadNotifications: p.unread}})
	}
	if keep.notificationsSwept() {
		runs = append(runs, scopedNotifications{scope: entities.RetentionScope{Except: covered}, keep: keep})
	}
	return runs
}

// planInstances is the period of each project of an organization that set
// one for finished instances.
func planInstances(policy entities.RetentionPolicy, projects map[uuid.UUID][]uuid.UUID) map[uuid.UUID]int {
	periods := map[uuid.UUID]int{}
	for organization, kinds := range policy {
		days, ok := kinds[entities.RetentionFinishedInstances]
		if !ok {
			continue
		}
		for _, project := range projects[organization] {
			periods[project] = days
		}
	}
	return periods
}

// notificationPeriodsOf is the notification periods kinds sets, and whether
// it sets any.
func notificationPeriodsOf(kinds map[entities.RetentionKind]int) (map[entities.RetentionKind]int, bool) {
	periods := map[entities.RetentionKind]int{}
	for _, kind := range []entities.RetentionKind{entities.RetentionReadNotifications, entities.RetentionUnreadNotifications} {
		if days, ok := kinds[kind]; ok {
			periods[kind] = days
		}
	}
	return periods, len(periods) > 0
}

func hasKind(kinds map[entities.RetentionKind]int, kind entities.RetentionKind) bool {
	_, ok := kinds[kind]
	return ok
}
