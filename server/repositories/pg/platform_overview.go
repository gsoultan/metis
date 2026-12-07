package pg

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/storm/v2/runtime/caduceusdrv"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/store/job"
	"github.com/gsoultan/metis/server/repositories/store/processinstance"
	"github.com/gsoultan/metis/server/repositories/store/project"
	"github.com/gsoultan/metis/server/repositories/store/task"
	"github.com/gsoultan/metis/server/repositories/store/userorganization"
)

type platformOverviewRepository struct{ conn }

// NewPlatformOverviewRepository returns what the platform team's overview
// reads. Installation-wide, so no tenant scope applies.
func NewPlatformOverviewRepository(c *db.Conn) contracts.PlatformOverviewRepository {
	return &platformOverviewRepository{conn{conn: c}}
}

// databaseStats is one statement, so a database is read in one round trip.
// The size is the catalogue's figure, which PostgreSQL keeps without scanning.
const databaseStats = `SELECT pg_database_size(current_database()),
	(SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()),
	current_setting('max_connections')::bigint`

// databaseReadTimeout bounds each database's read, so one that hangs does not
// hold the overview.
const databaseReadTimeout = 3 * time.Second

func (r *platformOverviewRepository) Databases(ctx context.Context) []entities.PlatformDatabase {
	out := []entities.PlatformDatabase{readDatabase(ctx, "main", r.conn.conn.Main())}
	envs := r.conn.conn.EnvironmentPools()
	names := make([]uuid.UUID, 0, len(envs))
	for id := range envs {
		names = append(names, id)
	}
	sort.Slice(names, func(i, j int) bool { return names[i].String() < names[j].String() })
	for _, id := range names {
		out = append(out, readDatabase(ctx, id.String(), envs[id]))
	}
	return out
}

func readDatabase(ctx context.Context, name string, pool *caduceusdrv.Pool) entities.PlatformDatabase {
	d := entities.PlatformDatabase{Name: name}
	if pool == nil {
		d.Error = "no connection is open to it"
		return d
	}
	stat := pool.Stat()
	d.PoolInUse, d.PoolSize = stat.AcquiredConns, stat.MaxConns
	ctx, cancel := context.WithTimeout(ctx, databaseReadTimeout)
	defer cancel()
	if err := pool.QueryRow(ctx, databaseStats).Scan(&d.SizeBytes, &d.Connections, &d.MaxConnections); err != nil {
		d.Error = fmt.Sprintf("could not read it: %v", err)
	}
	return d
}

func (r *platformOverviewRepository) Jobs(ctx context.Context, at time.Time) (entities.PlatformJobs, error) {
	ex, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return entities.PlatformJobs{}, err
	}
	var out entities.PlatformJobs
	due := job.New().Where(job.Status.Eq(string(entities.JobPending)), job.NextRunAt.Lte(at.UTC()))
	if out.Waiting, err = due.Count(ctx, ex); err != nil {
		return out, fmt.Errorf("could not count the jobs waiting: %w", err)
	}
	if out.Waiting > 0 {
		oldest, found, err := due.Order(job.NextRunAt.Asc()).Limit(1).One(ctx, ex)
		if err != nil {
			return out, fmt.Errorf("could not read the job waiting longest: %w", err)
		}
		if found {
			since := oldest.NextRunAt.UTC()
			out.OldestWaitingSince = &since
		}
	}
	if out.Running, err = job.New().Where(job.Status.Eq(string(entities.JobRunning))).Count(ctx, ex); err != nil {
		return out, fmt.Errorf("could not count the jobs running: %w", err)
	}
	if out.Failed, err = job.New().Where(job.Status.Eq(string(entities.JobFailed))).Count(ctx, ex); err != nil {
		return out, fmt.Errorf("could not count the jobs that failed: %w", err)
	}
	return out, nil
}

// waitingTaskStates are the tasks somebody still has to act on.
var waitingTaskStates = []string{
	string(entities.TaskUnclaimed), string(entities.TaskClaimed),
	string(entities.TaskDelegated), string(entities.TaskEscalated),
}

func (r *platformOverviewRepository) Usage(ctx context.Context, organizations []uuid.UUID) (map[uuid.UUID]entities.PlatformOrganizationUsage, error) {
	out := map[uuid.UUID]entities.PlatformOrganizationUsage{}
	if len(organizations) == 0 {
		return out, nil
	}
	main, err := r.conn.conn.MainExecutor(ctx)
	if err != nil {
		return nil, err
	}
	memberships, err := userorganization.New().
		Where(userorganization.OrganizationID.In(uuidsToRaw(organizations)...)).Unordered().All(ctx, main, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the memberships: %w", err)
	}
	for _, m := range memberships {
		id := uuid.UUID(m.OrganizationID)
		u := out[id]
		u.Members++
		if roles, err := membershipRoles(m.Roles); err == nil && slices.Contains(roles, entities.RoleAdmin) {
			u.Administrators++
		}
		out[id] = u
	}

	projects, err := project.New().
		Where(project.OrganizationID.In(uuidsToRaw(organizations)...)).Unordered().All(ctx, main, nil)
	if err != nil {
		return nil, fmt.Errorf("could not read the projects: %w", err)
	}
	byOrganization := map[uuid.UUID][]uuid.UUID{}
	for _, p := range projects {
		id := uuid.UUID(p.OrganizationID)
		byOrganization[id] = append(byOrganization[id], uuid.UUID(p.ID))
	}

	runtime, err := r.conn.conn.Executor(ctx)
	if err != nil {
		return nil, err
	}
	for id, ids := range byOrganization {
		u := out[id]
		u.Projects = int64(len(ids))
		in := uuidsToRaw(ids)
		if u.RunningProcesses, err = processinstance.New().Where(processinstance.ProjectID.In(in...),
			processinstance.Status.Eq(string(entities.ProcessActive))).Count(ctx, runtime); err != nil {
			return nil, fmt.Errorf("could not count an organization's running processes: %w", err)
		}
		if u.WaitingTasks, err = task.New().Where(task.ProjectID.In(in...),
			task.Status.In(waitingTaskStates...)).Count(ctx, runtime); err != nil {
			return nil, fmt.Errorf("could not count an organization's waiting tasks: %w", err)
		}
		out[id] = u
	}
	return out, nil
}
