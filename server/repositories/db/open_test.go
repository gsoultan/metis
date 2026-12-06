package db

import (
	"os"
	"testing"
)

// The main pool carries the ported repositories — most of what the engine
// runs — and was sized by the driver's default: the larger of 4 and the
// machine's CPU count. METIS_DB_MAX_OPEN_CONNS, documented as the pool size,
// reached only GORM's pool, so on a 64-core node each replica could open 64
// connections nobody had configured.
func TestTheMainPoolIsSizedByTheDocumentedSetting(t *testing.T) {
	// Read from the configuration NewPool opens with: opening the pool itself
	// connects, to find a database that is not there at start.
	const dsn = "postgres://metis@127.0.0.1:1/metis?sslmode=disable"

	for _, tc := range []struct {
		name, env, dsn string
		want           int
	}{
		{name: "the default", dsn: dsn, want: 25},
		{name: "the setting", env: "7", dsn: dsn, want: 7},
		{name: "a DSN that says so itself", env: "7", dsn: dsn + "&pool_max_conns=3", want: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("METIS_DB_MAX_OPEN_CONNS", tc.env)
			config, err := poolConfig(tc.dsn)
			if err != nil {
				t.Fatalf("read the connection string: %v", err)
			}
			if config.MaxConns != tc.want {
				t.Fatalf("the main pool holds up to %d connections, want %d", config.MaxConns, tc.want)
			}
		})
	}
}

// A connection string written for a pooler in transaction mode keeps no
// statement on the server, as it did under pgx: one kept there is lost when
// the pooler hands the next statement to another server connection.
func TestAStringWrittenForAPoolerKeepsNoStatementOnTheServer(t *testing.T) {
	const dsn = "postgres://metis@127.0.0.1:1/metis?sslmode=disable"
	for _, tc := range []struct {
		name, dsn string
		keeps     bool
	}{
		{name: "the default", dsn: dsn, keeps: true},
		{name: "describe_exec", dsn: dsn + "&default_query_exec_mode=describe_exec"},
		{name: "a statement cache of none", dsn: dsn + "&statement_cache_capacity=0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := poolConfig(tc.dsn)
			if err != nil {
				t.Fatalf("read the connection string: %v", err)
			}
			if keeps := config.StatementCacheCapacity >= 0; keeps != tc.keeps {
				t.Fatalf("StatementCacheCapacity = %d; keeps statements = %v, want %v",
					config.StatementCacheCapacity, keeps, tc.keeps)
			}
		})
	}
}

// storm's scanners read binary. Under pgx a text query mode — a common
// setting behind PgBouncer — made a boolean decode inverted with no error,
// and such a pool was refused at start. caduceus has one protocol, and the
// pool asks for every column storm decodes in binary whatever the connection
// string says, so a string written for that mode is served correctly instead.
func TestAPoolReadsBinaryWhateverTheConnectionStringAsks(t *testing.T) {
	dsn := os.Getenv("METIS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("METIS_TEST_POSTGRES_DSN is not set")
	}
	for _, mode := range []string{"simple_protocol", "exec"} {
		t.Run(mode, func(t *testing.T) {
			pool, err := NewPool(t.Context(), dsn+" default_query_exec_mode="+mode)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer pool.Close()
			rows, err := pool.Query(t.Context(), "SELECT true, false", nil)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			defer rows.Close()
			if !rows.Next() {
				t.Fatalf("no row: %v", rows.Err())
			}
			got := rows.RawValues()
			if len(got) != 2 || len(got[0]) != 1 || got[0][0] != 1 || len(got[1]) != 1 || got[1][0] != 0 {
				t.Fatalf("true, false arrived as %q, want the binary bytes 1 and 0", got)
			}
		})
	}
}
