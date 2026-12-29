package pg

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/server/repositories/store"
	"github.com/gsoultan/metis/server/repositories/store/incident"
	"github.com/gsoultan/metis/server/repositories/store/job"
	"github.com/gsoultan/metis/server/repositories/store/processinstance"
	"github.com/gsoultan/storm/v2/runtime"
)

type jobRepository struct{ conn }

// NewJobRepository returns the queue of work the engine has to come back to —
// timers, retries, service calls.
//
// Deliberately not tenant-scoped. The job worker spans every organization by
// design: one that could only see a single tenant's timers would leave everyone
// else's processes stopped, and there is no request context on a poll loop to
// resolve a tenant from anyway.
func NewJobRepository(c *db.Conn) contracts.JobRepository {
	return &jobRepository{conn{conn: c}}
}

func (r *jobRepository) Create(ctx context.Context, j models.JobModel) (uuid.UUID, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	payload, err := sealedJSONOf(j.Payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not encode the job's payload: %w", err)
	}
	ins := job.Create()
	if id := uuid.UUID(j.ID); id != uuid.Nil {
		ins.SetID(id)
	}
	ins.SetInstanceID(uuid.UUID(j.InstanceID))
	ins.SetDefinitionID(uuid.UUID(j.DefinitionID))
	organization, err := r.organizationOf(ctx, ex, j)
	if err != nil {
		return uuid.Nil, err
	}
	if organization != uuid.Nil {
		ins.SetOrganizationID(organization)
	} else {
		ins.SetOrganizationIDNull()
	}
	ins.SetNodeID(j.NodeID)
	ins.SetType(string(j.Type))
	ins.SetStatus(string(j.Status))
	ins.SetPayload(payload)
	ins.SetRetries(int64(j.Retries))
	ins.SetMaxRetries(int64(j.MaxRetries))
	ins.SetRepeatsRemaining(int64(j.RepeatsRemaining))
	ins.SetNextRunAt(j.NextRunAt)
	setOrNullString(ins.SetIterationID, ins.SetIterationIDNull, j.IterationID)
	setOrNullString(ins.SetLockedBy, ins.SetLockedByNull, j.LockedBy)
	setOrNullString(ins.SetLastError, ins.SetLastErrorNull, j.LastError)
	if j.LockExpires != nil {
		ins.SetLockExpires(*j.LockExpires)
	}
	row, err := ins.Insert(ctx, ex)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not create the job: %w", err)
	}
	return row.ID, nil
}

func (r *jobRepository) Get(ctx context.Context, id uuid.UUID) (models.JobModel, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return models.JobModel{}, err
	}
	row, found, err := job.New().Where(job.ID.Eq(id)).One(ctx, ex)
	if err != nil {
		return models.JobModel{}, fmt.Errorf("could not read the job: %w", err)
	}
	if !found {
		return models.JobModel{}, fmt.Errorf("%w: no such job", apierr.ErrNotFound)
	}
	return jobFrom(row)
}

func (r *jobRepository) Update(ctx context.Context, j models.JobModel) error {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return err
	}
	row, found, err := job.New().Where(job.ID.Eq(uuid.UUID(j.ID))).One(ctx, ex)
	if err != nil {
		return fmt.Errorf("could not read the job: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: no such job", apierr.ErrNotFound)
	}
	mut := job.Mutate(row)
	if err := setJobFields(&mut, j); err != nil {
		return err
	}
	if err := mut.Update(ctx, ex); err != nil {
		return fmt.Errorf("could not update the job: %w", err)
	}
	return nil
}

// GetPending returns work that is due and not already held, each
// organization's oldest first, in turns.
//
// An expired lock counts as unheld: the worker that took it is gone, and
// leaving its work permanently claimed would strand every process waiting on
// it. A job left running — a killed pod, a crash, a status write that failed —
// is offered again once its lease has expired, and Lock counts reclaiming one
// as an attempt.
//
// In turns because oldest first alone was not fair. One organization that
// queued ten thousand timers at once had every worker until they had all run,
// and another's approval reminder, due a second later, waited behind every one
// of them. Now each organization with work due has its oldest job in the first
// turn, its second oldest in the second, and so on, oldest first within a
// turn: a round of fifty jobs among five organizations runs ten of each if
// they all have ten due, and all of one organization's if nobody else has any.
// Jobs made before migration 44 carry no organization and take their turns as
// one more.
//
// A round looks at no more than claimOwnersPerRound organizations, starting
// from a different place each time; see fairClaimable. Whatever that leaves of
// the round is filled oldest first, as before, so a round is never smaller
// for being fair.
func (r *jobRepository) GetPending(ctx context.Context, limit int) ([]models.JobModel, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	from := uuid.New()
	held, err := suspendedScope(ctx, r.conn.conn)
	if err != nil {
		return nil, err
	}
	var offered []turnOf
	for _, status := range []models.JobStatus{models.JobPending, models.JobRunning} {
		fair, err := claimable(ctx, ex, status, now, limit, from, held)
		if err != nil {
			return nil, fmt.Errorf("could not read the %s jobs that are due: %w", status, err)
		}
		offered = append(offered, fair...)
	}
	slices.SortStableFunc(offered, func(a, b turnOf) int {
		if a.turn != b.turn {
			return cmp.Compare(a.turn, b.turn)
		}
		return a.row.NextRunAt.Compare(b.row.NextRunAt)
	})
	offered = offered[:min(len(offered), limit)]

	rows := make([]job.Row, 0, limit)
	taken := map[[16]byte]bool{}
	for _, o := range offered {
		rows = append(rows, o.row)
		taken[o.row.ID] = true
	}
	if len(rows) < limit {
		rest, err := oldestDue(ctx, ex, now, limit+len(taken), held)
		if err != nil {
			return nil, err
		}
		for _, row := range rest {
			if len(rows) == limit {
				break
			}
			if !taken[row.ID] {
				rows = append(rows, row)
			}
		}
	}
	return jobsFrom(rows)
}

// oldestDue is the claim as it was before it took turns: the due jobs whose
// lease is free, oldest first, whoever they belong to.
//
// Two ranges rather than one query over both statuses. Each reads the claim
// index in order and stops at the limit; one query over two statuses has to
// gather every due row and sort it — measured with 100,000 jobs due, 18.8ms a
// call against 0.04ms for each range.
func oldestDue(ctx context.Context, ex runtime.Executor, now time.Time, limit int, held suspended) ([]job.Row, error) {
	var rows []job.Row
	for _, status := range []models.JobStatus{models.JobPending, models.JobRunning} {
		due, err := notSuspended(job.New().
			Where(job.Status.Eq(string(status)), job.NextRunAt.Lte(now)).
			Any(job.LockExpires.Lt(now), job.LockExpires.IsNull()), held).
			Order(job.NextRunAt.Asc()).
			Limit(int64(limit)).
			All(ctx, ex, nil)
		if err != nil {
			return nil, fmt.Errorf("could not read the %s jobs that are due: %w", status, err)
		}
		rows = append(rows, due...)
	}
	slices.SortFunc(rows, func(a, b job.Row) int { return a.NextRunAt.Compare(b.NextRunAt) })
	return rows, nil
}

// Backlog reports how far behind the queue is, for the metrics endpoint.
//
// Three small reads rather than one aggregate: each is a range on an indexed
// column, and a scrape every few seconds should not be the heaviest query the
// database runs.
// ForgetFinishedBefore deletes, a batch at a time, the jobs that will never
// run again: completed ones, and failed ones no unresolved incident names.
//
// Never a pending or a running job — those are work the engine owes. Never a
// failed job with an incident still open either: resolving the incident is
// what runs it again, and it reads the job to do so, so deleting the row
// would turn "retry" into an error. A failed job with no incident is one whose
// instance had ended; one whose incidents are all resolved was run again and
// failed once more after its instance had ended. Neither will run again.
//
// Old means neither due nor changed since cutoff. next_run_at is in the claim
// index beside status, so each batch is a range of it; updated_at is checked
// as well so a job finished after it was due is kept for the whole period
// from when it finished.
//
// An open incident is one a read of incidents returns: one marked deleted
// cannot be resolved, so it does not keep its job.
func (r *jobRepository) ForgetFinishedBefore(ctx context.Context, cutoff time.Time, scope entities.RetentionScope) (int64, error) {
	if !entities.IsSystemContext(ctx) {
		return 0, fmt.Errorf("%w: forgetting finished jobs spans every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return 0, err
	}
	cutoff = cutoff.UTC()
	// Marked deleted or not: a purge of jobs nothing keeps.
	finished := func(status models.JobStatus) job.Query {
		return jobsIn(job.New().Where(job.Status.Eq(string(status)), job.NextRunAt.Lt(cutoff), job.UpdatedAt.Lt(cutoff)), scope)
	}
	completed, err := db.PruneInBatches(ctx, func(limit int64) (int64, error) {
		return finished(models.JobCompleted).Limit(limit).HardDeleteBatch(ctx, ex)
	})
	if err != nil {
		return completed, fmt.Errorf("could not forget completed jobs: %w", err)
	}
	// A failed job an open incident names is what the incident is about, so
	// it stays until the incident is resolved.
	failed, err := db.PruneInBatches(ctx, func(limit int64) (int64, error) {
		return store.JobNotHavingIncidents(finished(models.JobFailed).Limit(limit),
			incident.Status.NotEq(string(models.IncidentResolved))).HardDeleteBatch(ctx, ex)
	})
	if err != nil {
		return completed + failed, fmt.Errorf("could not forget failed jobs: %w", err)
	}
	return completed + failed, nil
}

func (r *jobRepository) Backlog(ctx context.Context, now time.Time) (contracts.JobBacklog, error) {
	if !entities.IsSystemContext(ctx) {
		return contracts.JobBacklog{}, fmt.Errorf("%w: the job backlog spans every tenant", apierr.ErrForbidden)
	}
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return contracts.JobBacklog{}, err
	}
	now = now.UTC()
	due := job.New().Where(job.Status.Eq(string(models.JobPending)), job.NextRunAt.Lte(now))

	var backlog contracts.JobBacklog
	if backlog.Due, err = due.Count(ctx, ex); err != nil {
		return contracts.JobBacklog{}, fmt.Errorf("could not count the due jobs: %w", err)
	}
	if backlog.Due > 0 {
		oldest, err := due.Order(job.NextRunAt.Asc()).Limit(1).All(ctx, ex, nil)
		if err != nil {
			return contracts.JobBacklog{}, fmt.Errorf("could not read the oldest due job: %w", err)
		}
		if len(oldest) == 1 {
			backlog.OldestDue = oldest[0].NextRunAt
		}
	}
	if backlog.LeaseExpired, err = job.New().
		Where(job.Status.Eq(string(models.JobRunning)), job.LockExpires.Lt(now)).
		Count(ctx, ex); err != nil {
		return contracts.JobBacklog{}, fmt.Errorf("could not count the jobs whose lease ran out: %w", err)
	}
	return backlog, nil
}

// turnOf is a claimable job and its place in its organization's queue, from 1.
type turnOf struct {
	row  job.Row
	turn int64
}

// claimOwnersPerRound bounds how many organizations one round of the claim
// looks at.
//
// Finding the organizations is a seek each along ix_jobs_claim_by_organization,
// and so is reading each one's due jobs. Measured on PostgreSQL 16 with a
// prepared statement: 4ms a round with 50 organizations holding jobs, 8ms with
// 1,000, 0.8s with 100,000 — and a busy worker runs up to twenty rounds a
// tick. Bounded, a round costs what a thousand do at most — 10ms measured with
// 100,000 organizations holding jobs; an installation with more takes them a
// window at a time, starting at a random place each round, and the rest of
// each round is filled oldest first.
const claimOwnersPerRound = 1000

// claimable reads the due jobs in one status whose lease is free, never taken
// or expired, at most limit of each organization's, numbered in each by age,
// and the first limit of them by turn and then age, in one statement.
//
// The organizations are those with any job in the status, found by skipping
// along ix_jobs_claim_by_organization a seek at a time, not read from the
// organizations table: a job whose organization has no row there is still
// owed. At most claimOwnersPerRound of them, from the first at or after from,
// wrapping round to the start. Jobs with no organization, made before
// migration 44, are one more queue.
func claimable(ctx context.Context, ex runtime.Executor, status models.JobStatus, now time.Time, limit int, from uuid.UUID, held suspended) ([]turnOf, error) {
	due := notSuspended(job.New().
		Where(job.Status.Eq(string(status)), job.NextRunAt.Lte(now)).
		Any(job.LockExpires.IsNull(), job.LockExpires.Lt(now)), held).
		Order(job.NextRunAt.Asc(), job.ID.Asc()).
		Limit(int64(limit))
	owners := notSuspended(job.New().Where(job.Status.Eq(string(status))), held)
	found, err := due.AllTurns(ctx, ex, owners, from, claimOwnersPerRound, nil)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	offered := make([]turnOf, 0, len(found))
	for _, row := range found {
		offered = append(offered, turnOf{row: row.Row, turn: row.Turn})
	}
	return offered, nil
}

// notSuspended leaves out the jobs of a suspended organization: its timers,
// retries and service calls wait, due, until it is reactivated, and are taken
// then. A job made before migration 44 names no organization and is not held.
func notSuspended(q job.Query, held suspended) job.Query {
	if held.none() {
		return q
	}
	return q.Any(job.OrganizationID.IsNull(), job.OrganizationID.NotIn(held.organizations...))
}

// organizationOf is whose work a job is: the one the caller named, or the
// organization of its instance's project. uuid.Nil when the instance or its
// project is not there to say, or is deleted, which the claim treats as one
// more queue.
func (r *jobRepository) organizationOf(ctx context.Context, ex runtime.Executor, j models.JobModel) (uuid.UUID, error) {
	if j.OrganizationID != nil && uuid.UUID(*j.OrganizationID) != uuid.Nil {
		return uuid.UUID(*j.OrganizationID), nil
	}
	if uuid.UUID(j.InstanceID) == uuid.Nil {
		return uuid.Nil, nil
	}
	found, err := processinstance.New().Where(processinstance.ID.Eq(uuid.UUID(j.InstanceID))).Limit(1).AllOrganization(ctx, ex)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not read whose work the job is: %w", err)
	}
	if len(found) == 0 {
		return uuid.Nil, nil
	}
	return uuid.UUID(found[0].OrganizationID), nil
}

// ListByInstance returns every job an instance has, soonest first.
//
// Every one, not the store's first thousand. A repeating timer leaves a job
// per occurrence, so a long-running instance collects them, and the one still
// waiting is due last: behind a thousand that already ran, a migration never
// saw it and left it naming the old version.
func (r *jobRepository) ListByInstance(ctx context.Context, instanceID uuid.UUID) ([]models.JobModel, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	// The id breaks ties in due time, so the cursor is a position.
	rows, err := everyRow[job.Row](ctx, ex, job.New().
		Where(job.InstanceID.Eq(instanceID)).
		Order(job.NextRunAt.Asc(), job.ID.Asc()))
	if err != nil {
		return nil, fmt.Errorf("could not read the instance's jobs: %w", err)
	}
	return jobsFrom(rows)
}

// Lock claims a job for one worker, reporting whether the claim succeeded.
//
// A conditional update, and the condition is the whole mechanism: two workers
// racing for the same job both run this, the database applies one of them, and
// the loser sees no rows changed. Reading first and updating second would let
// both read "pending" and both proceed.
//
// Reclaiming a job whose worker died is counted as an attempt, in the same
// statement: the attempt it died in never reached the code that counts
// failures. Otherwise a job that kills its worker every time — a script that
// runs a pod out of memory — would be picked up by the next pod, and the next,
// forever, instead of ending as an incident somebody can look at. The guard
// reads the row as it was, so only a claim of a running job counts.
func (r *jobRepository) Lock(ctx context.Context, id uuid.UUID, lockDuration time.Duration, workerID string) (bool, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	running, pending := string(models.JobRunning), string(models.JobPending)
	var claim job.Mut
	claim.SetStatus(running)
	claim.SetLockedBy(workerID)
	claim.SetLockExpires(now.Add(lockDuration))
	claim.SetUpdatedAtNow()
	claim.IncRetriesWhenStatus(running)
	claimed, err := job.New().Where(job.ID.Eq(id)).
		AnyOf(job.And(job.Status.Eq(pending)), job.And(job.Status.Eq(running), job.LockExpires.Lt(now))).
		UpdateAll(ctx, ex, claim)
	if err != nil {
		return false, fmt.Errorf("could not lock the job: %w", err)
	}
	return claimed > 0, nil
}

// setJobFields writes every field a status write changes.
//
// The version as well as the node: a migration moves a job to another version
// of its process, and a job left naming the old one fires against a definition
// the instance no longer runs — a moved timer went looking for its new node in
// the old version and dismissed itself as stale.
func setJobFields(mut *job.Mut, j models.JobModel) error {
	payload, err := sealedJSONOf(j.Payload)
	if err != nil {
		return fmt.Errorf("could not encode the job's payload: %w", err)
	}
	mut.SetDefinitionID(uuid.UUID(j.DefinitionID))
	mut.SetStatus(string(j.Status))
	mut.SetPayload(payload)
	mut.SetRetries(int64(j.Retries))
	mut.SetMaxRetries(int64(j.MaxRetries))
	mut.SetRepeatsRemaining(int64(j.RepeatsRemaining))
	mut.SetNextRunAt(j.NextRunAt)
	mut.SetNodeID(j.NodeID)
	setOrNullString(mut.SetLockedBy, mut.SetLockedByNull, j.LockedBy)
	setOrNullString(mut.SetLastError, mut.SetLastErrorNull, j.LastError)
	if j.LockExpires != nil {
		mut.SetLockExpires(*j.LockExpires)
	} else {
		mut.SetLockExpiresNull()
	}
	return nil
}

// Renew moves the lease of a job this worker holds to lockDuration from now,
// and reports whether it still held it.
//
// A lease that has run out is not renewed, even while the row still names
// this worker: from the moment it ran out the job was on offer, and whether
// another replica took it since is chance. Every condition is on the row being
// written, so a claim by another worker that committed first leaves a row this
// does not match.
func (r *jobRepository) Renew(ctx context.Context, id uuid.UUID, workerID string, lockDuration time.Duration) (bool, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	var renew job.Mut
	renew.SetLockExpires(now.Add(lockDuration))
	renew.SetUpdatedAtNow()
	renewed, err := job.New().
		Where(job.ID.Eq(id), job.Status.Eq(string(models.JobRunning)), job.LockedBy.Eq(workerID), job.LockExpires.Gt(now)).
		UpdateAll(ctx, ex, renew)
	if err != nil {
		return false, fmt.Errorf("could not renew the job's lease: %w", err)
	}
	return renewed > 0, nil
}

// Settle writes the outcome of a job this worker holds, and refuses with
// contracts.ErrJobLeaseLost when it holds it no longer.
//
// The fence on a job's completion. A worker whose lease ran out — a call
// slower than the lease, a pause long enough to miss a renewal — may find
// another replica has claimed the job and run it. Writing its outcome over
// that one's would record a step twice; refusing it rolls back the work the
// write shares a transaction with. The lease's expiry is not a condition: a
// worker that finishes just after it, with nobody having claimed the job, is
// still the only one that ran it.
func (r *jobRepository) Settle(ctx context.Context, j models.JobModel, workerID string) error {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return err
	}
	var mut job.Mut
	if err := setJobFields(&mut, j); err != nil {
		return err
	}
	mut.SetUpdatedAtNow()
	settled, err := job.New().
		Where(job.ID.Eq(uuid.UUID(j.ID)), job.Status.Eq(string(models.JobRunning)), job.LockedBy.Eq(workerID)).
		UpdateAll(ctx, ex, mut)
	if err != nil {
		return fmt.Errorf("could not settle the job: %w", err)
	}
	if settled == 0 {
		return contracts.ErrJobLeaseLost
	}
	return nil
}

func jobsFrom(rows []job.Row) ([]models.JobModel, error) {
	out := make([]models.JobModel, 0, len(rows))
	for _, row := range rows {
		j, err := jobFrom(row)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func jobFrom(row job.Row) (models.JobModel, error) {
	payload, err := sealedMapOf(row.Payload)
	if err != nil {
		return models.JobModel{}, fmt.Errorf("could not decode a job's payload: %w", err)
	}
	j := models.JobModel{
		Base: models.Base{
			ID:        models.UUID(row.ID),
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		},
		InstanceID:       models.UUID(row.InstanceID),
		DefinitionID:     models.UUID(row.DefinitionID),
		NodeID:           row.NodeID,
		IterationID:      valueOr(row.IterationID),
		Type:             models.JobType(row.Type),
		Status:           models.JobStatus(row.Status),
		LockedBy:         valueOr(row.LockedBy),
		Payload:          payload,
		Retries:          int(row.Retries),
		MaxRetries:       int(row.MaxRetries),
		RepeatsRemaining: int(row.RepeatsRemaining),
		NextRunAt:        row.NextRunAt,
		LastError:        valueOr(row.LastError),
	}
	if expires, ok := row.LockExpires.Get(); ok {
		j.LockExpires = &expires
	}
	if organization, ok := row.OrganizationID.Get(); ok {
		id := models.UUID(organization)
		j.OrganizationID = &id
	}
	return j, nil
}

// jobsIn narrows q to scope's organizations, or to every job but theirs. A
// job that names no organization is the installation's.
func jobsIn(q job.Query, scope entities.RetentionScope) job.Query {
	switch {
	case len(scope.Only) > 0:
		return q.Where(job.OrganizationID.In(uuidsToRaw(scope.Only)...))
	case len(scope.Except) > 0:
		return q.AnyOf(job.And(job.OrganizationID.IsNull()), job.And(job.OrganizationID.NotIn(uuidsToRaw(scope.Except)...)))
	}
	return q
}
