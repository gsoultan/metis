package app

import (
	"context"
	"time"

	"github.com/gsoultan/metis/internal/pkg/retention"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/interceptors/security"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/payloads"
	"github.com/rs/zerolog/log"
)

// retentionSweepEvery is how often the tables that only ever grow are cut
// back. Their retention runs to minutes, hours and days, so a sweep more often
// than this would mostly find nothing to do.
const retentionSweepEvery = 10 * time.Minute

// sharedCountKept is how far back a rate-limit window has to start before it
// is removed: several one-minute windows, so only closed ones go, and a
// replica finishing a late exchange for the window that just closed still
// finds its row.
const sharedCountKept = 5 * time.Minute

// payloadSweepGrace is how long an instance's payload directory is left
// alone after it last changed, whatever the database says: longer than any
// transaction that creates an instance.
const payloadSweepGrace = time.Hour

// startRetentionSweeps cuts back the tables whose rows answer a question only
// for a while: has this webhook delivery been seen, has this request already
// been done, how much has this client sent this minute.
//
// Each of those models says a retention sweep works from its timestamp, and
// nothing ever started one. So all three grew for as long as the server ran,
// two of them keyed by whatever callers chose to send.
//
// The same pass re-offers external tasks stranded at zero retries (see
// reoffer), records what the clock has decided about requests for a second
// administrator (see expire: those nobody decided in time have expired, and
// approved ones whose run never reported were interrupted).
// It also cuts back variable snapshots and finished jobs, but only when an
// operator has said for how long to keep them; see optInRetention.
//
// It sweeps once at start-up, because an installation that is redeployed more
// often than the interval would otherwise never sweep, and then on a timer.
// Every replica sweeps. The deletes are idempotent, so two replicas sweeping at
// once cost one of them a wait on the other's row locks, which is cheaper than
// electing a single sweeper.
func (a *App) startRetentionSweeps(ctx context.Context) {
	ctx = entities.WithSystemContext(ctx)
	go func() {
		ticker := time.NewTicker(retentionSweepEvery)
		defer ticker.Stop()
		var announced optInRetention
		for i := 0; ; i++ {
			// Read again each pass: the periods can be changed on the Settings
			// page, and a new one should not wait for a restart. Said again
			// whenever it changes, because each one deletes rows.
			keep := resolveOptInRetention()
			if i == 0 || keep != announced {
				keep.announce()
				announced = keep
			}
			a.sweepRetention(ctx, time.Now(), keep)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// sweepRetention runs one pass over every table and every database that holds
// one.
func (a *App) sweepRetention(ctx context.Context, now time.Time, keep optInRetention) {
	forget(ctx, "shared_counters", "main", func(ctx context.Context) (int64, error) {
		return a.repo.SharedCounter().Prune(ctx, now.Add(-sharedCountKept))
	})

	// Deliveries and idempotency records are kept in the database of the port
	// the request arrived on, so a webhook posted to a staging port is
	// remembered in staging, and each environment needs its own sweep.
	//
	// The organizations' periods are kept in the main database and read once
	// for every runtime.
	plan, planned := a.loadRetentionPlan(ctx, now, keep)
	a.sweepRuntime(ctx, "main", now, keep, plan, planned)
	if a.storm == nil {
		return
	}
	for id := range a.storm.EnvironmentPools() {
		a.sweepRuntime(db.Bind(ctx, id), id.String(), now, keep, plan, planned)
	}
}

// sweepRuntime runs one pass over one database. planned is false when the
// organizations' periods could not be read; the sweeps they decide are then
// left for the next pass.
func (a *App) sweepRuntime(ctx context.Context, database string, now time.Time, keep optInRetention, plan retentionPlan, planned bool) {
	reoffer(ctx, database, a.repo.ExternalTask().ReofferStranded)
	forget(ctx, "webhook_deliveries", database, a.svc.ForgetOldDeliveries)
	// A worker is kept by the tasks' database, so each runtime forgets its own.
	forget(ctx, "external_task_workers", database, func(ctx context.Context) (int64, error) {
		return a.repo.ExternalTaskWorker().ForgetIdle(ctx, now.Add(-entities.WorkerForgottenAfter))
	})
	forget(ctx, "outgoing_webhook_deliveries", database, a.svc.ForgetOldOutgoingDeliveries)
	// No storm connection means idempotency records are held in the serving
	// process, which sweeps its own.
	if a.storm != nil {
		forget(ctx, "idempotency_records", database, func(ctx context.Context) (int64, error) {
			return security.ForgetIdempotencyRecords(ctx, a.storm, defaultHTTPIdempotencyTTL, now)
		})
	}
	// The ones an operator opts into. Instances live in each runtime's
	// database, so their snapshots and jobs do too.
	if planned {
		for _, run := range plan.snapshots {
			forget(ctx, "variable_snapshots", database, func(ctx context.Context) (int64, error) {
				return a.repo.VariableSnapshot().ForgetCapturedBefore(ctx, now.Add(-run.period), run.scope)
			})
		}
	}
	// A removed instance's kept values go after it: those of instances the
	// retention sweep removed, and of instances whose creation was rolled back.
	// The hour leaves alone an instance being created now, whose row is not
	// committed yet.
	if payloads.Enabled() {
		forget(ctx, "payloads", database, func(ctx context.Context) (int64, error) {
			removed, err := payloads.SweepGone(ctx, now.Add(-payloadSweepGrace), a.repo.Process().Existing)
			return int64(removed), err
		})
	}
	if planned {
		a.sweepPlanned(ctx, database, now, plan)
	}
	// Every runtime archives its own. Finished instances are archived, not
	// removed: see ArchiveFinished. What decides whether an instance is still
	// needed — its deviations, the holds on its case, its process's period —
	// is written to the database the instance runs in, so each runtime's
	// sweep reads its own, and keeps its archive beside its instances.
	// Production run as an environment is archived like production run as
	// an installation's own runtime.
	//
	// It runs whether or not the installation has a period: an administrator
	// may have given one process a period of its own, and the sweep then
	// removes that process's instances and no other's. With no period
	// anywhere it reads one row and archives nothing.
	if planned {
		forget(ctx, "process_instances", database, func(ctx context.Context) (int64, error) {
			return a.repo.Process().ArchiveFinished(ctx, now, keep.finishedInstances, plan.instanceProjects)
		})
	}
	// The audit log's older months, after the instances: an entry about an
	// instance archived this pass can go in the same pass.
	if planned && keep.auditMonths > 0 {
		forget(ctx, "audit_logs", database, func(ctx context.Context) (int64, error) {
			return a.repo.AuditArchive().Archive(ctx, entities.AuditArchiveScope{
				Before: entities.AuditArchiveBefore(now, keep.auditMonths), Organizations: plan.projectOrganizations})
		})
	}
	moveArchiveRecords(ctx, a.repo.Archive().MoveRecordsOut)
	if planned {
		for _, run := range plan.archive {
			forget(ctx, "archived_instances", database, func(ctx context.Context) (int64, error) {
				return a.repo.Archive().ForgetArchivedBefore(ctx, now.Add(-run.period), run.scope)
			})
		}
		for _, run := range plan.auditArchive {
			forget(ctx, "archived_audit_parts", database, func(ctx context.Context) (int64, error) {
				return a.repo.AuditArchive().ForgetArchivedBefore(ctx, now.Add(-run.period), run.scope)
			})
		}
	}
	expire(ctx, database, func(ctx context.Context) (entities.SweptRequests, error) {
		return a.svc.SweepDeviationRequests(ctx, now)
	})
}

// The retention an operator sets, in days: see the retention package for the
// settings and their defaults. Unset, variable snapshots and archived
// instances are kept: they are history somebody may still read, and only an
// operator decides to delete it. Finished instances are archived after their
// default period; archiving removes nothing, it moves an instance out of the
// tables the engine works in. Jobs that will never run again and old
// notifications about no instance are the engine's bookkeeping and a
// person's messages, not records of a case, so they go on a default period
// unless set otherwise.
const (
	envRetainVariableSnapshotsDays   = retention.EnvVariableSnapshotsDays
	envRetainCompletedJobsDays       = retention.EnvCompletedJobsDays
	envRetainFinishedInstancesDays   = retention.EnvFinishedInstancesDays
	envRetainArchiveDays             = retention.EnvArchiveDays
	envRetainReadNotificationsDays   = retention.EnvReadNotificationsDays
	envRetainUnreadNotificationsDays = retention.EnvUnreadNotificationsDays
	envRetainAuditLiveMonths         = retention.EnvAuditLiveMonths
)

// optInRetention is how long each swept table keeps a row; zero means the
// table is not swept at all.
//
// Finished instances are business records — what was decided, and when — so
// they are archived, not removed, and then with care: see
// ProcessRepository.ArchiveFinished, which keeps live any instance a deviation
// was recorded or asked for on. Archived instances are removed only when an
// operator has said for how long to keep the archive.
type optInRetention struct {
	variableSnapshots time.Duration
	finishedJobs      time.Duration
	finishedInstances time.Duration
	archive           time.Duration
	// Notifications about no instance: read or cleared, and not.
	readNotifications   time.Duration
	unreadNotifications time.Duration
	// auditMonths is how many whole months the audit log stays live before
	// older months are archived; 0 keeps every entry live.
	auditMonths int
}

func resolveOptInRetention() optInRetention {
	return optInRetention{
		variableSnapshots:   wholeDays(retention.Days(envRetainVariableSnapshotsDays)),
		finishedJobs:        wholeDays(retention.DaysOr(envRetainCompletedJobsDays, retention.DefaultCompletedJobsDays)),
		finishedInstances:   wholeDays(retention.DaysOr(envRetainFinishedInstancesDays, retention.DefaultArchiveAfterDays)),
		archive:             wholeDays(retention.Days(envRetainArchiveDays)),
		readNotifications:   wholeDays(retention.DaysOr(envRetainReadNotificationsDays, retention.DefaultReadNotificationsDays)),
		unreadNotifications: wholeDays(retention.DaysOr(envRetainUnreadNotificationsDays, retention.DefaultUnreadNotificationsDays)),
		auditMonths:         retention.AuditLiveMonths(),
	}
}

// wholeDays is n days.
func wholeDays(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

// announce says at boot which of the opt-in sweeps are on, because each one
// deletes rows and an operator reading the log should not have to infer it.
func (k optInRetention) announce() {
	if k.variableSnapshots > 0 {
		log.Info().Str("table", "variable_snapshots").Dur("kept", k.variableSnapshots).
			Msg("Variable snapshots older than the retention period are removed")
	}
	if k.finishedJobs > 0 {
		log.Info().Str("table", "jobs").Dur("kept", k.finishedJobs).
			Msg("Completed jobs, and failed ones no open incident names, older than the retention period are removed")
	}
	if k.finishedInstances > 0 {
		log.Info().Str("table", "process_instances").Dur("kept", k.finishedInstances).
			Msg("Completed and cancelled instances older than the retention period are archived with their tasks, " +
				"service calls, incidents, notifications, variable history and audit trail, and can be opened from the project's archive; " +
				"any instance with a deviation, an open incident or a retention hold stays live")
	}
	if k.archive > 0 {
		log.Info().Str("table", "archived_instances").Dur("kept", k.archive).
			Msg("Archived instances older than the archive's retention period are removed")
	}
	if k.auditMonths > 0 {
		log.Info().Str("table", "audit_logs").Int("live_months", k.auditMonths).
			Msg("The audit log's months before those kept live are archived, sealed, one part per organization and month, with the " +
				"batch operations and decided requests for a second administrator of those months; they can be opened and exported " +
				"from the organization's audit archive. An entry or request about an instance still in the working tables stays live")
	}
	if k.notificationsSwept() {
		log.Info().Str("table", "notifications").Dur("read_kept", k.readNotifications).Dur("unread_kept", k.unreadNotifications).
			Msg("Notifications about no instance are removed once older than their period, read or cleared ones sooner than unread ones; " +
				"a notification about an instance is kept for as long as the instance is live, and leaves with it when it is archived")
	}
}

// notificationsSwept is whether either notification period is on.
func (k optInRetention) notificationsSwept() bool {
	return k.readNotifications > 0 || k.unreadNotifications > 0
}

// moveArchiveRecords moves the records archived since the last pass to the
// store the operator chose for them, after the transactions that archived
// them have committed. Not retention, but the same shape: once for each
// runtime, safe to run twice.
func moveArchiveRecords(ctx context.Context, run func(context.Context) (int64, error)) {
	moved, err := run(ctx)
	if moved > 0 {
		log.Info().Int64("moved", moved).Msg("Moved archived instances' records to their store")
	}
	if err != nil {
		log.Warn().Err(err).Msg("Could not move every archived instance's record to its store; those left are kept in the database " +
			"and can still be opened, and the next sweep tries again.")
	}
}

// expire writes down what the clock has decided about the requests for a
// second administrator. Not retention, but the same shape as reoffer: every
// replica, every database, safe to run twice.
//
// Two things, said apart because they are different facts. A request that
// still waited past its deadline has expired: nobody decided it. An approved
// request whose run did not report back in the time a run is given was
// interrupted: somebody did decide, and the run then stopped — a server that
// went down mid-run leaves exactly this, so it is worth a warning.
//
// The clock has already decided each of them: it reads as expired, or as
// interrupted, and cannot be approved or run under whether or not this has
// run. What the pass adds is the record — the request says so, a waive's
// ledger row and trail say so, and what the request held can be asked for
// again without anybody having to ask. A pass can close some requests and
// fail on another, so it says what it closed and, separately, that it could
// not finish.
func expire(ctx context.Context, database string, run func(context.Context) (entities.SweptRequests, error)) {
	swept, err := run(ctx)
	if swept.Expired > 0 {
		log.Info().Str("database", database).Int64("expired", swept.Expired).
			Msg("Recorded the expiry of requests waiting for a second administrator that nobody decided in time")
	}
	if swept.Interrupted > 0 {
		log.Warn().Str("database", database).Int64("interrupted", swept.Interrupted).
			Msg("Recorded that approved requests for a second administrator were interrupted: each had been approved, and no run of it " +
				"reported back in the time one is given. What such a run had done stands; what remains has to be asked for again.")
	}
	if err != nil {
		log.Warn().Err(err).Str("database", database).
			Msg("Could not record everything the clock has decided about requests for a second administrator; each reads as expired " +
				"or interrupted and none can be approved or run under, but its row says otherwise until a sweep succeeds.")
	}
}

// reoffer puts back on offer the external tasks that ran out of retries with
// no incident to say so. Not retention, but the same shape: every replica, every
// database, idempotent. Repairing any is worth a warning, since in steady state
// there are none — each one was work nobody was offered and nobody was told of.
func reoffer(ctx context.Context, database string, run func(context.Context) (int64, error)) {
	reoffered, err := run(ctx)
	if err != nil {
		log.Warn().Err(err).Str("database", database).
			Msg("Could not re-offer external tasks that ran out of retries with no incident; they stay off offer until a sweep succeeds.")
		return
	}
	if reoffered > 0 {
		log.Warn().Str("database", database).Int64("reoffered", reoffered).
			Msg("Re-offered external tasks that had run out of retries with no incident to say so")
	}
}

// forget runs one sweep and says what came of it. The loop has nobody to
// return an error to, and a sweep that had stopped working would otherwise
// look exactly like one with nothing to do.
func forget(ctx context.Context, table, database string, prune func(context.Context) (int64, error)) {
	removed, err := prune(ctx)
	if err != nil {
		log.Warn().Err(err).Str("table", table).Str("database", database).Int64("removed", removed).
			Msg("A retention sweep failed; the table keeps growing until one succeeds.")
		return
	}
	if removed > 0 {
		log.Info().Str("table", table).Str("database", database).Int64("removed", removed).
			Msg("Retention sweep")
	}
}

// notificationCutoffs is when a read and an unread notification must have
// been made before to be removed. A period that is off is the zero time,
// which nothing was made before. A read notification is never kept longer
// than an unread one, whatever the two settings say.
func (k optInRetention) notificationCutoffs(now time.Time) (read, unread time.Time) {
	never := time.Time{}
	unread, read = never, never
	if k.unreadNotifications > 0 {
		unread = now.Add(-k.unreadNotifications)
	}
	if k.readNotifications > 0 {
		read = now.Add(-k.readNotifications)
	}
	if read.Before(unread) {
		read = unread
	}
	return read, unread
}

// sweepPlanned runs the job and notification sweeps once for each period in
// force, each over the rows of the organizations it is theirs.
func (a *App) sweepPlanned(ctx context.Context, database string, now time.Time, plan retentionPlan) {
	for _, run := range plan.jobs {
		forget(ctx, "jobs", database, func(ctx context.Context) (int64, error) {
			return a.repo.Job().ForgetFinishedBefore(ctx, now.Add(-run.period), run.scope)
		})
	}
	for _, run := range plan.notifications {
		forget(ctx, "notifications", database, func(ctx context.Context) (int64, error) {
			read, unread := run.keep.notificationCutoffs(now)
			return a.repo.Notification().ForgetUnlinkedBefore(ctx, read, unread, run.scope)
		})
	}
}
