package app

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
)

func TestTheRetentionPlan(t *testing.T) {
	keep := optInRetention{finishedJobs: wholeDays(30), readNotifications: wholeDays(90), unreadNotifications: wholeDays(365)}
	shorter, forever, readOnly, quiet := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	p1, p2, p3, p4 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	policy := entities.RetentionPolicy{
		shorter:  {entities.RetentionCompletedJobs: 7, entities.RetentionFinishedInstances: 30},
		forever:  {entities.RetentionCompletedJobs: 0, entities.RetentionReadNotifications: 0, entities.RetentionUnreadNotifications: 0},
		readOnly: {entities.RetentionReadNotifications: 14},
		quiet:    {entities.RetentionReadNotifications: 30},
	}
	projects := map[uuid.UUID][]uuid.UUID{shorter: {p1}, forever: {p2}, readOnly: {p3, p4}}

	plan := planRetention(keep, policy, projects)

	t.Run("jobs", func(t *testing.T) {
		if len(plan.jobs) != 2 {
			t.Fatalf("the job runs are %+v, want two", plan.jobs)
		}
		for _, run := range plan.jobs {
			switch {
			case run.period == wholeDays(7):
				if !slices.Equal(run.scope.Only, []uuid.UUID{shorter}) {
					t.Errorf("the 7-day run covers %v, want only the organization that set it", run.scope.Only)
				}
			case run.period == keep.finishedJobs:
				if len(run.scope.Only) != 0 || !sameSet(run.scope.Except, []uuid.UUID{shorter, forever}) {
					t.Errorf("the installation's run is %+v, want every organization but the two that set a period", run.scope)
				}
			default:
				t.Errorf("a job run keeps %v, which nobody set", run.period)
			}
		}
	})

	t.Run("notifications", func(t *testing.T) {
		// forever keeps both for ever: no run. quiet has no projects: no
		// run. readOnly reads its 14 days, and the installation's 365 unread.
		if len(plan.notifications) != 2 {
			t.Fatalf("the notification runs are %+v, want two", plan.notifications)
		}
		for _, run := range plan.notifications {
			if len(run.scope.Only) > 0 {
				if !sameSet(run.scope.Only, []uuid.UUID{p3, p4}) || run.keep.readNotifications != wholeDays(14) ||
					run.keep.unreadNotifications != keep.unreadNotifications {
					t.Errorf("the organization's run is %+v, want its projects on 14 read and 365 unread days", run)
				}
				continue
			}
			if !sameSet(run.scope.Except, []uuid.UUID{p2, p3, p4}) || run.keep != keep {
				t.Errorf("the installation's run is %+v, want every project but those of organizations that set a period", run)
			}
		}
	})

	t.Run("instances", func(t *testing.T) {
		if len(plan.instanceProjects) != 1 || plan.instanceProjects[p1] != 30 {
			t.Errorf("the instance periods are %v, want only the project of the organization that set 30 days", plan.instanceProjects)
		}
	})
}

func TestAnInstallationThatKeepsJobsForEverRunsOnlyTheOrganizations(t *testing.T) {
	organization := uuid.New()
	runs := planJobs(0, entities.RetentionPolicy{organization: {entities.RetentionCompletedJobs: 10}})
	if len(runs) != 1 || runs[0].period != wholeDays(10) {
		t.Errorf("the runs are %+v, want only the organization's 10 days", runs)
	}
	if runs := planJobs(0, nil); len(runs) != 0 {
		t.Errorf("with nothing set and the installation keeping for ever the runs are %+v, want none", runs)
	}
}

func sameSet(got, want []uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	for _, id := range want {
		if !slices.Contains(got, id) {
			return false
		}
	}
	return true
}

func TestTheArchiveIsDeletedOnlyWhereSomebodySetAPeriod(t *testing.T) {
	keeps, deletes := uuid.New(), uuid.New()
	p1, p2 := uuid.New(), uuid.New()
	policy := entities.RetentionPolicy{
		keeps:   {entities.RetentionArchivedInstances: 0, entities.RetentionArchivedAudit: 0},
		deletes: {entities.RetentionArchivedInstances: 400, entities.RetentionArchivedAudit: 500, entities.RetentionVariableSnapshots: 30},
	}
	projects := map[uuid.UUID][]uuid.UUID{keeps: {p1}, deletes: {p2}}
	plan := planRetention(optInRetention{}, policy, projects)

	if len(plan.archive) != 1 || plan.archive[0].period != wholeDays(400) || !slices.Equal(plan.archive[0].scope.Only, []uuid.UUID{p2}) {
		t.Errorf("with the installation keeping the archive, the archive runs are %+v, want only the 400 days of the organization that set them", plan.archive)
	}
	if len(plan.auditArchive) != 1 || plan.auditArchive[0].period != wholeDays(500) || !slices.Equal(plan.auditArchive[0].scope.Only, []uuid.UUID{deletes}) {
		t.Errorf("the archived audit runs are %+v, want only the organization that set 500 days", plan.auditArchive)
	}
	if len(plan.snapshots) != 1 || !slices.Equal(plan.snapshots[0].scope.Only, []uuid.UUID{p2}) {
		t.Errorf("the snapshot runs are %+v, want only the projects of the organization that set 30 days", plan.snapshots)
	}

	plan = planRetention(optInRetention{archive: wholeDays(700)}, policy, projects)
	for _, run := range plan.archive {
		if len(run.scope.Except) > 0 && !sameSet(run.scope.Except, []uuid.UUID{p1, p2}) {
			t.Errorf("the installation's archive run is %+v, want every project but those of organizations that set a period", run)
		}
	}
	if len(plan.archive) != 2 {
		t.Errorf("the archive runs are %+v, want the organization's and the installation's", plan.archive)
	}
}
