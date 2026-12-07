package impl

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sync"
	"time"

	"github.com/gsoultan/metis/internal/pkg/clamp"
	"github.com/gsoultan/storm/v2/pglock"
	"github.com/gsoultan/storm/v2/runtime/caduceusdrv"

	"github.com/gsoultan/caduceus"
	"github.com/rs/zerolog/log"
)

// PostgresLocker is a Strategy implementation of DistributedLocker built on
// PostgreSQL advisory locks, for coordinating work that must have exactly one
// owner across engine replicas.
//
// **It pins a connection per held lock, and that is not an optimisation.**
// Advisory locks are *session*-scoped, while a connection pool is a pool: a naive
// implementation acquires on whichever connection the pool hands out and
// releases on whichever it hands out next. When those differ,
// pg_advisory_unlock runs on a session that holds nothing — it returns false
// and raises a warning the driver discards, so the release *reports success*
// while the lock stays held on an idle pooled connection for as long as that
// connection lives. Every other replica then waits on a lock whose owner
// finished long ago. That was the behaviour here until it was reproduced by
// tests/postgres/advisory_lock_test.go.
//
// TTL behaviour: the ttl argument is deliberately ignored. Advisory locks have
// no time-based expiry; a lock lives until it is released or its session ends.
// What that buys is crash safety — a replica that dies loses its connections,
// and Postgres drops the locks with them, so no lock outlives its owner. What
// it does not buy is rescue from a live-but-wedged holder, so callers that need
// that must add a heartbeat or use a TTL-capable backend.
//
// Callers must pair every successful TryAcquire with exactly one Release, or
// the pinned connection is withheld from the pool until the process exits.
type PostgresLocker struct {
	pool *caduceusdrv.Pool

	// mu guards held. Locks are taken from several worker goroutines, so the
	// map from key to its pinned session needs the same protection the
	// underlying pool already gives itself.
	mu   sync.Mutex
	held map[string]*pinnedSession
}

// pinnedSession is a pooled connection kept for one held lock. The pool lends
// a connection only for the length of a callback, so a goroutine sits in that
// callback holding it, and Release hands it the context to unlock with.
type pinnedSession struct {
	release chan context.Context
	done    chan error
}

// unlock runs the unlock on the pinned session and gives it back to the pool.
func (s *pinnedSession) unlock(ctx context.Context) error {
	s.release <- ctx
	return <-s.done
}

// NewPostgresLocker creates a new PostgresLocker backed by the given pool.
func NewPostgresLocker(pool *caduceusdrv.Pool) *PostgresLocker {
	return &PostgresLocker{pool: pool, held: make(map[string]*pinnedSession)}
}

// errNotHeld is an unlock that found the session holding no such lock.
var errNotHeld = errors.New("the session did not hold it")

// TryAcquire attempts a non-blocking advisory lock via pg_try_advisory_lock,
// pinning the session that takes it so Release can run on that same session.
// The key is hashed to the 64-bit integer the advisory lock functions take.
func (l *PostgresLocker) TryAcquire(ctx context.Context, key string, _ time.Duration) (bool, error) {
	type outcome struct {
		acquired bool
		err      error
	}
	result := make(chan outcome, 1)
	session := &pinnedSession{release: make(chan context.Context), done: make(chan error, 1)}
	id := hashKey(key)

	go func() {
		reported := false
		err := l.pool.Acquire(ctx, func(conn *caduceus.Conn) error {
			acquired, err := pglock.TryLock(ctx, caduceusdrv.Conn{C: conn}, id)
			if err != nil {
				// The pool closes the session if the failure left it broken.
				return err
			}
			reported = true
			result <- outcome{acquired: acquired}
			if !acquired {
				// Nothing to keep the session for: it goes back to the pool.
				return nil
			}

			// Release hands over the context to unlock with; the one that
			// took the lock may be long gone by then.
			unlockCtx := <-session.release
			released, err := pglock.Unlock(unlockCtx, caduceusdrv.Conn{C: conn}, id) //nolint:contextcheck // Release's context, not TryAcquire's
			if err == nil && !released {
				err = errNotHeld
			}
			if err != nil {
				// A session we could not unlock on must not go back to the
				// pool holding the lock. Closing it ends the session, and
				// PostgreSQL frees its locks with it; the pool discards a
				// closed connection rather than lending it out again.
				closeCtx, cancel := context.WithTimeout(context.WithoutCancel(unlockCtx), time.Second) //nolint:contextcheck // Release's context, kept past its cancel so the close runs
				if closeErr := conn.Close(closeCtx); closeErr != nil {                                 //nolint:contextcheck // see closeCtx above
					log.Warn().Err(closeErr).Str("key", key).Msg("Could not close an advisory lock session that would not unlock")
				}
				cancel()
			}
			session.done <- err
			return nil
		})
		if !reported {
			// No connection was lent, or the try failed on it.
			result <- outcome{err: err}
		}
	}()

	got := <-result
	if got.err != nil {
		return false, fmt.Errorf("postgres advisory lock acquire %q: %w", key, got.err)
	}
	if !got.acquired {
		// Somebody else holds it.
		return false, nil
	}

	l.mu.Lock()
	previous, alreadyHeld := l.held[key]
	l.held[key] = session
	l.mu.Unlock()

	if alreadyHeld {
		// Defensive: two successful acquires of one key by one locker should be
		// impossible, since the second runs on a different session and Postgres
		// would refuse it. If it ever happens, releasing the session we just
		// displaced is better than leaking it silently — and saying so, because
		// reaching here means an assumption above is wrong.
		log.Warn().Str("key", key).Msg("Displaced an existing advisory lock session for the same key")
		if err := previous.unlock(ctx); err != nil {
			log.Warn().Err(err).Str("key", key).Msg("Could not unlock the displaced advisory lock session")
		}
	}
	return true, nil
}

// Release releases the advisory lock on the same session that took it, then
// returns that session to the pool.
//
// Releasing a key this locker does not hold is not an error: a caller unwinding
// after a failed acquire should not have to know whether the acquire got far
// enough to matter, and reporting one here would turn a tidy cleanup path into
// a spurious error in the log.
func (l *PostgresLocker) Release(ctx context.Context, key string) error {
	l.mu.Lock()
	session, held := l.held[key]
	delete(l.held, key)
	l.mu.Unlock()

	if !held {
		return nil
	}

	// The session is given back to the pool whatever the unlock's outcome, and
	// closed first when the unlock failed, so a session we can no longer
	// unlock on is never kept or lent out still holding the lock.
	if err := session.unlock(ctx); err != nil {
		// errNotHeld: with a pinned connection this should be unreachable, and
		// it is precisely the silent failure this type exists to avoid — so it
		// is reported rather than discarded.
		return fmt.Errorf("postgres advisory lock release %q: %w", key, err)
	}
	return nil
}

// hashKey converts an arbitrary string key into a stable int64 for advisory lock IDs.
func hashKey(key string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return clamp.Int64FromUint64(h.Sum64())
}
