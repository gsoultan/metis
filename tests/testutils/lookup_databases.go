package testutils

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"testing"

	"github.com/gsoultan/caduceus"
	_ "github.com/gsoultan/caduceus/mssql/stdlib" // registers caduceus-sqlserver
	"github.com/gsoultan/caduceus/mysql"
	mysqlstdlib "github.com/gsoultan/caduceus/mysql/stdlib"
	"github.com/gsoultan/caduceus/stdlib"
	"github.com/gsoultan/caduceus/wire"

	"github.com/gsoultan/metis/internal/pkg/envvar"
)

// Servers a database lookup test may create databases and logins on. Each is
// an administrator's connection to the server, not to a database.
const (
	// MySQLDSNEnv is a DSN in go-sql-driver's form, e.g.
	// root:secret@tcp(127.0.0.1:3306)/
	MySQLDSNEnv = "METIS_TEST_MYSQL_DSN"
	// SQLServerDSNEnv is a URL in go-mssqldb's form, e.g.
	// sqlserver://sa:Secret123!@127.0.0.1:1433?encrypt=disable
	SQLServerDSNEnv = "METIS_TEST_SQLSERVER_DSN"
)

// LookupDatabase is somebody else's database, as a database lookup reads it:
// its own database on the server, with a login that may read its tables and
// nothing else. That is the setup the connector's documentation asks for, so it
// is the one the tests exercise.
type LookupDatabase struct {
	// DSN connects as the reading login.
	DSN string
	// AdminDSN connects as the administrator that built it, to look behind the
	// lookup's back.
	AdminDSN string
}

// PostgresLookupDatabase builds one on the server METIS_TEST_POSTGRES_DSN
// names, running setup in it as the administrator first.
func PostgresLookupDatabase(t testing.TB, setup ...string) LookupDatabase {
	t.Helper()
	serverDSN := envvar.Get(PostgresDSNEnv)
	if serverDSN == "" {
		t.Skipf("set %s to run this against a live PostgreSQL instance", PostgresDSNEnv)
	}
	server, err := wire.ParseConfig(serverDSN)
	if err != nil {
		t.Fatalf("read %s: %v", PostgresDSNEnv, err)
	}
	name, password := "lookup_"+randomHex(t, 4), "Rd-"+randomHex(t, 12)

	admin := openSQL(t, "postgres", serverDSN)
	mustExec(t, admin, "CREATE DATABASE "+name)
	mustExec(t, admin, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", name, password))
	t.Cleanup(func() {
		// FORCE, because the lookup's pool still holds connections to it.
		dropQuietly(admin, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		dropQuietly(admin, "DROP ROLE IF EXISTS "+name)
	})

	adminDSN := postgresURL(server, server.User, server.Password, name)
	db := openSQL(t, "postgres", adminDSN)
	for _, statement := range setup {
		mustExec(t, db, statement)
	}
	mustExec(t, db, "GRANT USAGE ON SCHEMA public TO "+name)
	mustExec(t, db, "GRANT SELECT ON ALL TABLES IN SCHEMA public TO "+name)
	return LookupDatabase{DSN: postgresURL(server, name, password, name), AdminDSN: adminDSN}
}

// MySQLLookupDatabase builds one on the server METIS_TEST_MYSQL_DSN names.
func MySQLLookupDatabase(t testing.TB, setup ...string) LookupDatabase {
	t.Helper()
	serverDSN := envvar.Get(MySQLDSNEnv)
	if serverDSN == "" {
		t.Skipf("set %s to run this against a live MySQL instance", MySQLDSNEnv)
	}
	server, err := mysql.ParseConfig(serverDSN)
	if err != nil {
		t.Fatalf("read %s: %v", MySQLDSNEnv, err)
	}
	name, password := "lookup_"+randomHex(t, 4), "Rd-"+randomHex(t, 12)

	admin := openSQL(t, "mysql", serverDSN)
	mustExec(t, admin, "CREATE DATABASE "+name)
	mustExec(t, admin, fmt.Sprintf("CREATE USER '%s'@'%%' IDENTIFIED BY '%s'", name, password))
	t.Cleanup(func() {
		dropQuietly(admin, "DROP DATABASE IF EXISTS "+name)
		dropQuietly(admin, fmt.Sprintf("DROP USER IF EXISTS '%s'@'%%'", name))
	})

	adminDSN := mysqlDSN(server, server.User, server.Password, name)
	db := openSQL(t, "mysql", adminDSN)
	for _, statement := range setup {
		mustExec(t, db, statement)
	}
	mustExec(t, db, fmt.Sprintf("GRANT SELECT ON %s.* TO '%s'@'%%'", name, name))
	return LookupDatabase{DSN: mysqlDSN(server, name, password, name), AdminDSN: adminDSN}
}

// SQLServerLookupDatabase builds one on the server METIS_TEST_SQLSERVER_DSN
// names.
func SQLServerLookupDatabase(t testing.TB, setup ...string) LookupDatabase {
	t.Helper()
	serverDSN := envvar.Get(SQLServerDSNEnv)
	if serverDSN == "" {
		t.Skipf("set %s to run this against a live SQL Server instance", SQLServerDSNEnv)
	}
	// SQL Server enforces a password policy; this satisfies it.
	name, password := "lookup_"+randomHex(t, 4), "Rd-9x"+randomHex(t, 12)

	admin := openSQL(t, "sqlserver", serverDSN)
	mustExec(t, admin, "CREATE DATABASE "+name)
	mustExec(t, admin, fmt.Sprintf("CREATE LOGIN %s WITH PASSWORD = '%s', CHECK_POLICY = OFF", name, password))
	t.Cleanup(func() {
		dropQuietly(admin, "ALTER DATABASE "+name+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
		dropQuietly(admin, "DROP DATABASE IF EXISTS "+name)
		dropQuietly(admin, "DROP LOGIN "+name)
	})

	adminDSN := sqlServerDSN(t, serverDSN, "", "", name)
	db := openSQL(t, "sqlserver", adminDSN)
	for _, statement := range setup {
		mustExec(t, db, statement)
	}
	mustExec(t, db, fmt.Sprintf("CREATE USER %s FOR LOGIN %s", name, name))
	mustExec(t, db, "ALTER ROLE db_datareader ADD MEMBER "+name)
	return LookupDatabase{DSN: sqlServerDSN(t, serverDSN, name, password, name), AdminDSN: adminDSN}
}

func postgresURL(server *wire.Config, user, password, database string) string {
	sslMode := "disable"
	if server.TLSConfig != nil {
		sslMode = "require"
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     server.Host + ":" + strconv.Itoa(int(server.Port)),
		Path:     "/" + database,
		RawQuery: "sslmode=" + sslMode,
	}
	return u.String()
}

// mysqlDSN is the server's DSN pointed at a database as user, in
// go-sql-driver's form.
func mysqlDSN(server *mysql.Config, user, password, database string) string {
	return fmt.Sprintf("%s:%s@%s(%s)/%s", user, password, server.Network, server.Address, database)
}

// sqlServerDSN is the server's URL pointed at a database, and at another login
// when one is given.
func sqlServerDSN(t testing.TB, serverDSN, user, password, database string) string {
	t.Helper()
	u, err := url.Parse(serverDSN)
	if err != nil {
		t.Fatalf("read %s: %v", SQLServerDSNEnv, err)
	}
	if user != "" {
		u.User = url.UserPassword(user, password)
	}
	query := u.Query()
	query.Set("database", database)
	u.RawQuery = query.Encode()
	return u.String()
}

func openSQL(t testing.TB, driver, dsn string) *sql.DB {
	t.Helper()
	var db *sql.DB
	switch driver {
	case "postgres":
		config, err := wire.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("read a PostgreSQL connection string: %v", err)
		}
		db = stdlib.OpenDB(config, caduceus.Options{})
	case "mysql":
		config, err := mysql.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("read a MySQL connection string: %v", err)
		}
		db = sql.OpenDB(mysqlstdlib.NewConnector(config))
	case "sqlserver":
		var err error
		if db, err = sql.Open("caduceus-sqlserver", dsn); err != nil {
			t.Fatalf("open %s: %v", driver, err)
		}
	default:
		t.Fatalf("no driver %q", driver)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustExec(t testing.TB, db *sql.DB, statement string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// dropQuietly is cleanup: a database already gone is fine, and a failure here
// is a leftover on a test server, not a failed test.
func dropQuietly(db *sql.DB, statement string) {
	_, _ = db.ExecContext(context.Background(), statement)
}

func randomHex(t testing.TB, bytes int) string {
	t.Helper()
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("random: %v", err)
	}
	return hex.EncodeToString(b)
}
