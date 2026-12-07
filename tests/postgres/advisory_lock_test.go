package postgres_test

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/metis/internal/pkg/config"
	serviceimpl "github.com/gsoultan/metis/server/domains/services/impl"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2/runtime/caduceusdrv"
)

// PostgreSQL advisory locks are *session*-scoped, and PostgresLocker is handed a
// connection *pool*. Those two facts do not compose on their own: an acquire and
// its matching release run on whichever connection the pool hands out, and
// pg_advisory_unlock on a session that does not hold the lock does nothing at
// all — it returns false and raises a warning the driver discards.
//
// The consequence is not a failed release, which would at least be visible. It
// is a lock that stays held on an idle pooled connection for as long as that
// connection lives, while the caller is told the release succeeded. Every other
// replica then waits on a lock whose owner has already moved on.
//
// These tests pin the property that matters — release must actually release,
// including when the release lands on a different connection than the acquire.

// openPool returns a pool against the test PostgreSQL, skipping when no DSN
// is configured, like every other test in this package.
func openPool(t *testing.T, maxConns int) *caduceusdrv.Pool {
	t.Helper()
	dsn := os.Getenv(testutils.PostgresDSNEnv)
	if dsn == "" {
		t.Skipf("set %s to run advisory lock tests against a live PostgreSQL", testutils.PostgresDSNEnv)
	}
	cfg, err := caduceusdrv.ParseConfig(config.PostgresURL(dsn))
	if err != nil {
		t.Fatalf("read the DSN: %v", err)
	}
	cfg.MaxConns = maxConns
	pool, err := caduceusdrv.NewPoolConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	return pool
}

// TestAdvisoryLockReleasesWhenTheReleaseLandsOnAnotherConnection is the
// reproduction. Holding the acquiring connection out of the pool forces the
// release onto a different session, which is the ordinary case under any real
// concurrency — it is only hidden in a single-threaded test because the pool
// hands the same connection straight back.
func TestAdvisoryLockReleasesWhenTheReleaseLandsOnAnotherConnection(t *testing.T) {
	ctx := t.Context()
	const key = "gobpm-test:cross-connection-release"

	owner := serviceimpl.NewPostgresLocker(openPool(t, 4))
	rival := serviceimpl.NewPostgresLocker(openPool(t, 4))

	acquired, err := owner.TryAcquire(ctx, key, time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if !acquired {
		t.Fatal("could not acquire a fresh lock; a previous run may have leaked it")
	}

	// A second replica must not get it while it is held.
	if held, err := rival.TryAcquire(ctx, key, time.Minute); err != nil {
		t.Fatalf("rival acquire while held: %v", err)
	} else if held {
		t.Fatal("two replicas hold the same lock at once")
	}

	if err := owner.Release(ctx, key); err != nil {
		t.Fatalf("release: %v", err)
	}

	// The whole point: after a release that reported success, the lock must
	// genuinely be free for another replica.
	got, err := rival.TryAcquire(ctx, key, time.Minute)
	if err != nil {
		t.Fatalf("rival acquire after release: %v", err)
	}
	if !got {
		t.Fatal("the lock is still held after Release reported success: the unlock ran on a pooled connection that never held it")
	}
	if err := rival.Release(ctx, key); err != nil {
		t.Fatalf("rival release: %v", err)
	}
}

// TestAdvisoryLockSurvivesPoolChurn runs enough acquire/release cycles across
// concurrent keys that the pool must hand out different connections, which is
// the condition the single-cycle case cannot guarantee on its own.
func TestAdvisoryLockSurvivesPoolChurn(t *testing.T) {
	ctx := t.Context()
	pool := openPool(t, 4)
	locker := serviceimpl.NewPostgresLocker(pool)
	rival := serviceimpl.NewPostgresLocker(openPool(t, 4))

	for i := range 8 {
		key := "gobpm-test:churn"

		acquired, err := locker.TryAcquire(ctx, key, time.Minute)
		if err != nil {
			t.Fatalf("cycle %d acquire: %v", i, err)
		}
		if !acquired {
			t.Fatalf("cycle %d: the previous cycle's release did not free the lock", i)
		}

		// Churn the pool so the release is unlikely to reuse the acquiring
		// connection: hold a few connections open across the release.
		giveBack := holdConnections(t, pool, 3)

		if err := locker.Release(ctx, key); err != nil {
			t.Fatalf("cycle %d release: %v", i, err)
		}
		giveBack()

		// An independent pool proves the lock is free at the server, not just
		// re-entrant within the session that took it.
		free, err := rival.TryAcquire(ctx, key, time.Minute)
		if err != nil {
			t.Fatalf("cycle %d rival acquire: %v", i, err)
		}
		if !free {
			t.Fatalf("cycle %d: lock leaked — Release reported success but the lock is still held", i)
		}
		if err := rival.Release(ctx, key); err != nil {
			t.Fatalf("cycle %d rival release: %v", i, err)
		}
	}
}

// TestAdvisoryLockAdmitsExactlyOneHolder is the guarantee the type exists for:
// several replicas racing for the same key, exactly one winner. Run under -race
// it also covers the map of pinned sessions, which is touched from every worker
// goroutine that takes a lock.
func TestAdvisoryLockAdmitsExactlyOneHolder(t *testing.T) {
	ctx := t.Context()
	const key = "gobpm-test:exactly-one"
	const replicas = 6

	lockers := make([]*serviceimpl.PostgresLocker, replicas)
	for i := range lockers {
		// A pool each: two goroutines sharing one pool could be handed the same
		// session, and advisory locks are re-entrant within a session, so that
		// would prove nothing about mutual exclusion between replicas.
		lockers[i] = serviceimpl.NewPostgresLocker(openPool(t, 2))
	}

	start := make(chan struct{})
	results := make(chan bool, replicas)
	var wg sync.WaitGroup
	for _, locker := range lockers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			acquired, err := locker.TryAcquire(ctx, key, time.Minute)
			if err != nil {
				results <- false
				return
			}
			results <- acquired
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	for acquired := range results {
		if acquired {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("%d replicas hold the lock at once, want exactly 1", winners)
	}

	for _, locker := range lockers {
		if err := locker.Release(ctx, key); err != nil {
			t.Fatalf("release: %v", err)
		}
	}

	// And the lock is genuinely free afterwards, not merely forgotten locally.
	after := serviceimpl.NewPostgresLocker(openPool(t, 2))
	free, err := after.TryAcquire(ctx, key, time.Minute)
	if err != nil {
		t.Fatalf("acquire after all releases: %v", err)
	}
	if !free {
		t.Fatal("the lock outlived every holder's release")
	}
	if err := after.Release(ctx, key); err != nil {
		t.Fatalf("final release: %v", err)
	}
}

// holdConnections takes up to n of pool's connections and keeps them until
// the returned function is called. The pool lends a connection for the length
// of a callback, so each is held by a goroutine waiting in one.
func holdConnections(t *testing.T, pool *caduceusdrv.Pool, n int) func() {
	t.Helper()
	release := make(chan struct{})
	var wg sync.WaitGroup
	taken := make(chan bool, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := pool.Acquire(t.Context(), func(*caduceus.Conn) error {
				taken <- true
				<-release
				return nil
			})
			if err != nil {
				taken <- false
			}
		}()
	}
	for range n {
		<-taken
	}
	return func() {
		close(release)
		wg.Wait()
	}
}
