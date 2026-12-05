package postgres_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/tests/testutils"
)

// A suspended organization's processes pause: its due jobs and its external
// tasks stay where they are, another organization's are claimed as before,
// and reactivating it releases what waited.
func TestASuspendedOrganizationsWorkWaitsUntilItIsReactivated(t *testing.T) {
	repo := repositories.NewRepository(testutils.SetupTestDB(t))
	ctx := entities.WithSystemContext(t.Context())

	_, heldOrg, heldProject := testutils.ScopedProject(t, repo)
	_, _, runningProject := testutils.ScopedProject(t, repo)

	job := func(project uuid.UUID, org uuid.UUID) uuid.UUID {
		t.Helper()
		definition, instance := caseIn(ctx, t, repo, project)
		owner := models.UUID(org)
		id, err := repo.Job().Create(ctx, models.JobModel{
			Base:       models.Base{ID: models.UUID(uuid.New())},
			InstanceID: models.UUID(instance), DefinitionID: models.UUID(definition),
			OrganizationID: &owner,
			Type:           "timer",
			Status:         models.JobPending,
			NextRunAt:      time.Now().UTC().Add(-time.Minute),
		})
		if err != nil {
			t.Fatalf("queue a job: %v", err)
		}
		return id
	}
	task := func(project uuid.UUID) uuid.UUID {
		t.Helper()
		definition, instance := caseIn(ctx, t, repo, project)
		m := &models.ExternalTaskModel{
			Base:                models.Base{ID: models.UUID(uuid.New())},
			ProjectID:           models.UUID(project),
			ProcessInstanceID:   models.UUID(instance),
			ProcessDefinitionID: models.UUID(definition),
			NodeID:              "ship",
			Topic:               "suspension",
			Retries:             3,
		}
		if err := repo.ExternalTask().Create(ctx, m); err != nil {
			t.Fatalf("park a task: %v", err)
		}
		return uuid.UUID(m.ID)
	}
	runningOrg := orgOf(t, repo, runningProject)

	heldJob, runningJob := job(heldProject, heldOrg), job(runningProject, runningOrg)
	heldTask, runningTask := task(heldProject), task(runningProject)

	if err := repo.Organization().Suspend(ctx, heldOrg, "owner", "unpaid invoices", time.Now()); err != nil {
		t.Fatalf("suspend: %v", err)
	}

	jobs := claimedJobs(t, repo)
	if slices.Contains(jobs, heldJob) {
		t.Error("a suspended organization's job was claimed")
	}
	if !slices.Contains(jobs, runningJob) {
		t.Error("another organization's job was not claimed")
	}
	tasks := fetchedTasks(t, repo)
	if slices.Contains(tasks, heldTask) {
		t.Error("a suspended organization's external task was offered")
	}
	if !slices.Contains(tasks, runningTask) {
		t.Error("another organization's external task was not offered")
	}

	if _, err := repo.Organization().Reactivate(ctx, heldOrg); err != nil {
		t.Fatalf("reactivate: %v", err)
	}
	if !slices.Contains(claimedJobs(t, repo), heldJob) {
		t.Error("the job did not run once the organization was reactivated")
	}
	if !slices.Contains(fetchedTasks(t, repo), heldTask) {
		t.Error("the external task was not offered once the organization was reactivated")
	}
}

// Suspending twice, or reactivating what is not suspended, says so.
func TestSuspensionChangesOnlyWhatItSays(t *testing.T) {
	repo := repositories.NewRepository(testutils.SetupTestDB(t))
	ctx := entities.WithSystemContext(t.Context())
	_, org := testutils.ScopedContext(t, repo)

	if _, err := repo.Organization().Reactivate(ctx, org); err == nil {
		t.Error("reactivating an organization that is not suspended succeeded")
	}
	if err := repo.Organization().Suspend(ctx, org, "owner", "audit", time.Now()); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if err := repo.Organization().Suspend(ctx, org, "owner", "again", time.Now()); err == nil {
		t.Error("suspending a suspended organization succeeded")
	}
	if err := repo.Organization().Suspend(ctx, uuid.New(), "owner", "nobody", time.Now()); err == nil {
		t.Error("suspending an organization that does not exist succeeded")
	}
	ids, err := repo.Organization().SuspendedIDs(ctx)
	if err != nil {
		t.Fatalf("list the suspended: %v", err)
	}
	if !slices.Contains(ids, org) {
		t.Error("the suspended organization is not listed as suspended")
	}
}

func orgOf(t *testing.T, repo repositories.Repository, project uuid.UUID) uuid.UUID {
	t.Helper()
	p, err := repo.Project().Get(entities.WithSystemContext(t.Context()), project)
	if err != nil {
		t.Fatalf("read the project: %v", err)
	}
	return uuid.UUID(p.OrganizationID)
}

func claimedJobs(t *testing.T, repo repositories.Repository) []uuid.UUID {
	t.Helper()
	offered, err := repo.Job().GetPending(t.Context(), 100)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	var ids []uuid.UUID
	for _, j := range offered {
		ids = append(ids, uuid.UUID(j.ID))
	}
	return ids
}

func fetchedTasks(t *testing.T, repo repositories.Repository) []uuid.UUID {
	t.Helper()
	offered, err := repo.ExternalTask().FetchAndLock(entities.WithSystemContext(t.Context()), "suspension", "worker-1", 100,
		int64(time.Minute/time.Millisecond))
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	var ids []uuid.UUID
	for _, task := range offered {
		ids = append(ids, uuid.UUID(task.ID))
	}
	return ids
}
