package app

import (
	"context"
	"io"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	stormdb "github.com/gsoultan/metis/server/repositories/db"
)

// Readiness has to ask the pool that serves the traffic.
//
// Only the GORM pool was pinged, while the storm pool carries most of the
// engine's queries; a replica whose storm pool could not reach the database
// reported ready and stayed in rotation, failing every request it was sent.
func TestReadinessFailsWhenThePoolCannotReachTheDatabase(t *testing.T) {
	dsn := os.Getenv("STORM_DSN")
	if dsn == "" {
		t.Skip("STORM_DSN is not set")
	}
	// Opening the pool connects, so the database is reached through a relay
	// that is cut once the pool is open: the pool then holds a connection
	// to a server that is gone and can open no other.
	relay := newCuttableRelay(t, dsn)
	conn, err := stormdb.Open(t.Context(), relay.dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)
	relay.cut()

	a := &App{storm: conn}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Every one of them: since GORM closes its pool after the migrations,
	// "database" asks the storm pool too, and passing it while the pool that
	// serves every request is unreachable is the failure this test exists for.
	for name, checker := range a.readinessCheckers() {
		if checker.Check(ctx) == nil {
			t.Errorf("the %s readiness check passed while the pool could not reach its database", name)
		}
	}
}

// cuttableRelay forwards TCP to the database until cut, then refuses new
// connections and ends the ones it carried.
type cuttableRelay struct {
	dsn      string
	listener net.Listener
	mu       sync.Mutex
	open     []net.Conn
}

func newCuttableRelay(t *testing.T, dsn string) *cuttableRelay {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("STORM_DSN is not a URL: %v", err)
	}
	target := u.Host
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	u.Host = listener.Addr().String()
	r := &cuttableRelay{dsn: u.String(), listener: listener}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", target) //nolint:gosec // the test database STORM_DSN names
			if err != nil {
				_ = client.Close()
				continue
			}
			r.mu.Lock()
			r.open = append(r.open, client, server)
			r.mu.Unlock()
			go func() { _, _ = io.Copy(server, client); _ = server.Close() }()
			go func() { _, _ = io.Copy(client, server); _ = client.Close() }()
		}
	}()
	t.Cleanup(r.cut)
	return r
}

func (r *cuttableRelay) cut() {
	_ = r.listener.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.open {
		_ = c.Close()
	}
	r.open = nil
}

// A pool that reaches its database is ready.
func TestReadinessPassesWhenThePoolReachesTheDatabase(t *testing.T) {
	dsn := os.Getenv("STORM_DSN")
	if dsn == "" {
		t.Skip("STORM_DSN is not set")
	}
	conn, err := stormdb.Open(t.Context(), dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(conn.Close)

	a := &App{storm: conn}
	for name, checker := range a.readinessCheckers() {
		if err := checker.Check(t.Context()); err != nil {
			t.Fatalf("%s failed against a reachable database: %v", name, err)
		}
	}
}

// Before setup there is no storm connection, and that is not a failure.
func TestReadinessPassesWithNoPoolYet(t *testing.T) {
	a := &App{}
	for name, checker := range a.readinessCheckers() {
		if err := checker.Check(t.Context()); err != nil {
			t.Fatalf("%s failed with nothing configured: %v", name, err)
		}
	}
}
