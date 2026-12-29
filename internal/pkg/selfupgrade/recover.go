package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/rs/zerolog/log"
)

// recover is the way back after the service was stopped. With the schema
// where it was, the previous release is reinstalled and started. With the
// schema moved, or unreadable, the backup is restored first: it was taken
// with metis stopped, so it holds every write there ever was and restoring it
// loses nothing. Only when the restore fails, or the database it leaves is not
// the one backed up, is metis left stopped for a person to restore by hand.
func (r *run) recover(ctx context.Context, previous verified, schemaBefore int64, cause error) (Status, error) {
	p := r.plan
	r.step("failed", cause.Error())
	// Stopped before anything else is decided. A service that will not stop
	// is carried in the cause, and nothing is restored under it.
	if err := p.Service.Stop(ctx); err != nil {
		cause = errors.Join(cause, fmt.Errorf("stop metis: %w", err))
		return r.finish(OutcomeNeedsRestore, "stopped",
			fmt.Errorf("%s did not come up and Metis could not be stopped to put the database back. Stop it, restore %s, then reinstall %s: %w",
				p.To, r.status.Backup, r.status.From, cause))
	}

	restored := false
	if schemaAfter, err := p.Database.SchemaVersion(ctx); err != nil || schemaAfter != schemaBefore {
		if err := r.restore(ctx, schemaBefore); err != nil {
			return r.finish(OutcomeNeedsRestore, "stopped",
				fmt.Errorf("%s did not come up after it changed the database, and the backup could not be put back automatically: %w. "+
					"Metis is stopped. Restore %s by hand, then reinstall %s: %w", p.To, err, r.status.Backup, r.status.From, cause))
		}
		restored = true
	}

	if err := p.Installer.Install(ctx, previous.pkgPath); err != nil {
		return r.finish(OutcomeNeedsRestore, "stopped", errors.Join(cause, fmt.Errorf("reinstall %s: %w", r.status.From, err)))
	}
	if err := p.Service.Start(ctx); err != nil {
		return r.finish(OutcomeNeedsRestore, "stopped", errors.Join(cause, fmt.Errorf("start %s again: %w", r.status.From, err)))
	}
	if err := r.waitFor(ctx, r.status.From); err != nil {
		return r.finish(OutcomeNeedsRestore, "stopped", errors.Join(cause, err))
	}
	if restored {
		return r.finish(OutcomeRolledBack, "rolled back", fmt.Errorf("%s did not come up after it changed the database, so the database was restored from %s, as it was when Metis stopped, and %s is serving again: %w",
			p.To, r.status.Backup, r.status.From, cause))
	}
	return r.finish(OutcomeRolledBack, "rolled back", fmt.Errorf("%s did not come up and nothing had migrated, so %s is serving again: %w", p.To, r.status.From, cause))
}

// restore puts the backup back and checks the database it leaves is the one
// that was backed up: the same schema and the same number of instances.
func (r *run) restore(ctx context.Context, schemaBefore int64) error {
	p := r.plan
	if err := p.Database.Restore(ctx, r.status.Backup); err != nil {
		return err
	}
	schema, err := p.Database.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("read the restored database: %w", err)
	}
	if schema != schemaBefore {
		return fmt.Errorf("the restored database is at schema %d, not %d as backed up", schema, schemaBefore)
	}
	instances, err := p.Database.Instances(ctx)
	if err != nil {
		return fmt.Errorf("count the restored instances: %w", err)
	}
	if instances != r.instancesBefore {
		return fmt.Errorf("the restored database holds %d instances, not %d as backed up", instances, r.instancesBefore)
	}
	r.step("restored", fmt.Sprintf("%s, schema %d, %d instances", r.status.Backup, schema, instances))
	return nil
}

// refuseRestarted ends an upgrade that stopped metis and changed nothing
// else: metis is started again before the refusal is recorded, and a start
// that fails is said, in words, beside the reason.
func (r *run) refuseRestarted(ctx context.Context, step, reason string, err error) (Status, error) {
	p := r.plan
	startErr := p.Service.Start(ctx)
	if startErr == nil {
		startErr = r.waitFor(ctx, r.status.From)
	}
	if startErr != nil {
		reason += fmt.Sprintf(" Metis %s could not be started again, so it is stopped: start the service by hand.", r.status.From)
		err = errors.Join(err, fmt.Errorf("start %s again: %w", r.status.From, startErr))
	}
	return r.refuse(step, reason, err)
}

// waitFor polls until the server answers ready with the version wanted.
func (r *run) waitFor(ctx context.Context, version string) error {
	p := r.plan
	deadline := time.Now().Add(p.StartTimeout)
	for {
		if got, err := p.Server.Version(ctx); err == nil && got == version && p.Server.Ready(ctx) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not answer ready within %s", version, p.StartTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(p.pollEvery()):
		}
	}
}

func (r *run) step(name, detail string) {
	at := r.plan.now()
	r.status.Step = name
	r.status.Steps = append(r.status.Steps, StepRecord{Name: name, Detail: detail, At: at})
	r.save()
}

// refuse ends an upgrade that changed nothing. reason is what the Upgrades
// page shows, in words for whoever asked for the upgrade; the error, with the
// step leading it so whoever reads it knows how far it got, is kept as Cause
// and returned for the journal.
func (r *run) refuse(step, reason string, err error) (Status, error) {
	cause := fmt.Errorf("%s: %w", step, err)
	r.status.Outcome = OutcomeRefused
	r.status.Step = step
	r.status.Detail = reason
	r.status.Cause = cause.Error()
	r.save()
	return r.status, cause
}

func (r *run) finish(outcome Outcome, step string, err error) (Status, error) {
	r.status.Outcome = outcome
	r.status.Step = step
	if err != nil {
		r.status.Detail = err.Error()
	}
	r.save()
	return r.status, err
}

func (r *run) save() {
	r.status.UpdatedAt = r.plan.now()
	// A status that cannot be written does not stop the upgrade: the steps
	// are what matter, and they are in the journal too.
	path := filepath.Join(r.plan.Dir, "status.json")
	if err := writeStatus(path, r.status); err != nil {
		log.Warn().Err(err).Str("path", path).Msg("upgrade: could not write its status")
		return
	}
	sharing(path, r.plan.StatusGID)
}

// lock takes an exclusive lock on path, so two upgrades never overlap.
func lock(path string) (func(), error) {
	f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		closing(f, "the upgrade lock")
		return nil, errors.New("another upgrade is already running")
	}
	return func() {
		// Closing the file releases the lock too, so an unlock that fails
		// is only said.
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); err != nil {
			log.Debug().Err(err).Msg("upgrade: could not release its lock")
		}
		closing(f, "the upgrade lock")
	}, nil
}
