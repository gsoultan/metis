package selfupgrade

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/metis/internal/pkg/releasemanifest"
)

// pollTimeout bounds one read of the database while the new release starts,
// so a read that hangs cannot stall the wait past its deadline.
const pollTimeout = 10 * time.Second

// waitForUpgraded waits for the new release to answer ready.
//
// Its first start migrates the database before it listens, so for as long as
// that takes no probe answers. On a large database that is longer than
// StartTimeout, and stopping the service then would cut a migration off half
// way: the steps done are kept, the one running is rolled back, and the
// previous release can no longer read the database. So while the schema moves
// or a migration holds schema_migrations, the start is making progress and the
// wait goes on, up to MigrateTimeout. Each change the schema makes is a step,
// for the Upgrades page. A start that shows no progress for StartTimeout has
// failed, as before.
func (r *run) waitForUpgraded(ctx context.Context, target releasemanifest.Manifest, schemaBefore int64) error {
	p := r.plan
	started := time.Now()
	lastProgress := started
	schema := schemaBefore
	for {
		if got, err := p.Server.Version(ctx); err == nil && got == p.To && p.Server.Ready(ctx) {
			return nil
		}
		now := time.Now()
		if moved, ok := r.schemaMoved(ctx, schema); ok {
			schema = moved
			lastProgress = now
			r.step("migrating", migratingDetail(target, schemaBefore, schema))
		} else if r.migrating(ctx) {
			lastProgress = now
		}
		switch {
		case now.Sub(started) > p.migrateTimeout():
			return fmt.Errorf("%s was still starting after %s, the longest a first start may take; the database is at schema %d of %d",
				p.To, p.migrateTimeout(), schema, target.SchemaVersion)
		case now.Sub(lastProgress) > p.StartTimeout:
			return fmt.Errorf("%s did not answer ready within %s", p.To, p.StartTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(p.pollEvery()):
		}
	}
}

// schemaMoved reads the schema and reports it when it differs from last. A
// read that fails is no progress: the deadline decides.
func (r *run) schemaMoved(ctx context.Context, last int64) (int64, bool) {
	ctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()
	schema, err := r.plan.Database.SchemaVersion(ctx)
	if err != nil || schema == last {
		return last, false
	}
	return schema, true
}

// migrating is whether a migration holds schema_migrations. A read that fails
// is no progress.
func (r *run) migrating(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()
	busy, err := r.plan.Database.Migrating(ctx)
	return err == nil && busy
}

func (p *Plan) migrateTimeout() time.Duration {
	if p.MigrateTimeout < p.StartTimeout {
		return p.StartTimeout
	}
	return p.MigrateTimeout
}

func (p *Plan) pollEvery() time.Duration {
	if p.PollEvery <= 0 {
		return 2 * time.Second
	}
	return p.PollEvery
}

// maxPlannedNames bounds how many changes the planned step names; the count
// is always whole.
const maxPlannedNames = 5

// plannedDetail says what the new release will do to the database at its
// first start, from its signed manifest, before anything is stopped.
func plannedDetail(m releasemanifest.Manifest, schema int64) string {
	pending := m.Pending(schema)
	if schema == 0 {
		return fmt.Sprintf("the database is empty and %s creates it at schema %d", m.Release, m.SchemaVersion)
	}
	if len(pending) == 0 {
		return fmt.Sprintf("the database is at schema %d and %s changes nothing in it", schema, m.Release)
	}
	names := make([]string, 0, min(len(pending), maxPlannedNames))
	for _, step := range pending[:min(len(pending), maxPlannedNames)] {
		names = append(names, fmt.Sprintf("%d %s", step.Version, step.Name))
	}
	if len(pending) > maxPlannedNames {
		names = append(names, fmt.Sprintf("and %d more", len(pending)-maxPlannedNames))
	}
	noun := "changes"
	if len(pending) == 1 {
		noun = "change"
	}
	return fmt.Sprintf("the database is at schema %d; %s applies %d %s at its first start, after the backup: %s",
		schema, m.Release, len(pending), noun, strings.Join(names, ", "))
}

// migratingDetail says how far the first start has taken the database.
func migratingDetail(m releasemanifest.Manifest, from, at int64) string {
	done, total := 0, len(m.Pending(from))
	name := ""
	for _, step := range m.Pending(from) {
		if step.Version <= at {
			done++
		}
		if step.Version == at {
			name = " (" + step.Name + ")"
		}
	}
	return fmt.Sprintf("schema %d%s, %d of %d changes applied", at, name, done, total)
}
