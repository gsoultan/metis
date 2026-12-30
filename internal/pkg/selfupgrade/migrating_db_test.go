package selfupgrade

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/caduceus"
)

// withSearchPath points dsn's connections at schema, in either form of
// connection string.
func withSearchPath(dsn, schema string) string {
	if strings.Contains(dsn, "://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "search_path=" + schema
	}
	return dsn + " search_path=" + schema
}

// Migrating is read from PostgreSQL's own lock table, against a real server:
// a lock a migration holds on schema_migrations is seen from another session,
// and nothing is seen once it commits, or where there is no such table.
func TestMigratingSeesTheMigrationLock(t *testing.T) {
	dsn := os.Getenv("METIS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("METIS_TEST_POSTGRES_DSN is not set")
	}
	ctx := t.Context()
	admin, err := caduceus.Connect(ctx, dsn, caduceus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	schema := fmt.Sprintf("selfupgrade_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(t.Context(), "DROP SCHEMA "+schema+" CASCADE") })
	db := Postgres{DSN: withSearchPath(dsn, schema)}

	if busy, err := db.Migrating(ctx); err != nil || busy {
		t.Fatalf("with no schema_migrations: busy %v, err %v", busy, err)
	}
	if _, err := admin.Exec(ctx, "CREATE TABLE "+schema+".schema_migrations (version bigint PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if busy, err := db.Migrating(ctx); err != nil || busy {
		t.Fatalf("with nothing migrating: busy %v, err %v", busy, err)
	}

	migration, err := caduceus.Connect(ctx, db.DSN, caduceus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = migration.Close(ctx) })
	for _, sql := range []string{"BEGIN", "LOCK TABLE schema_migrations IN EXCLUSIVE MODE"} {
		if _, err := migration.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if busy, err := db.Migrating(ctx); err != nil || !busy {
		t.Fatalf("while a migration holds the lock: busy %v, err %v", busy, err)
	}
	// The upgrade reads the schema while the step runs, and is not held up.
	if v, err := db.SchemaVersion(ctx); err != nil || v != 0 {
		t.Fatalf("schema version under the lock: %d, %v", v, err)
	}
	if _, err := migration.Exec(ctx, "COMMIT"); err != nil {
		t.Fatal(err)
	}
	if busy, err := db.Migrating(ctx); err != nil || busy {
		t.Fatalf("after the migration committed: busy %v, err %v", busy, err)
	}
}
