package sqlconnector

import (
	"testing"

	"github.com/gsoultan/caduceus/mysql"
	"github.com/gsoultan/caduceus/wire"
)

// A connection string is an administrator's, and could ask for the settings
// that would let one query run two statements, or let the database read files
// from this machine. These run with no database: they are about what the
// connector forces, whatever it was given. That a two-statement query is
// refused by the server is proved against a live one in the lookup suites.
func TestPostgresSessionsAreReadOnlyAndNamed(t *testing.T) {
	config, err := wire.ParseConfig("postgres://svc:pw@db.internal/crm?default_query_exec_mode=simple_protocol&application_name=theirs")
	if err != nil {
		t.Fatal(err)
	}
	hardenPostgres(config)
	if config.RuntimeParams["default_transaction_read_only"] != "on" {
		t.Error("sessions are not read-only by default")
	}
	if config.RuntimeParams["application_name"] != "theirs" {
		t.Error("an application name the administrator chose was replaced")
	}

	config, _ = wire.ParseConfig("postgres://svc:pw@db.internal/crm?default_transaction_read_only=off")
	hardenPostgres(config)
	if config.RuntimeParams["default_transaction_read_only"] != "on" {
		t.Error("a connection string turned read-only sessions off")
	}
	if config.RuntimeParams["application_name"] != applicationName {
		t.Errorf("application_name = %q", config.RuntimeParams["application_name"])
	}
}

// hostaddr is the address dialled when it is set, so it is held to the host
// policy as well as the host it names.
func TestPostgresHostAddrIsHeldToTheHostPolicy(t *testing.T) {
	config, err := wire.ParseConfig("host=allowed.internal hostaddr=10.9.8.7 user=svc dbname=crm")
	if err != nil {
		t.Fatal(err)
	}
	if err := permitPostgres(config, hostPolicyOf("allowed.internal")); err == nil {
		t.Fatal("a hostaddr outside the allowed hosts was let through")
	}
	if err := permitPostgres(config, hostPolicyOf("allowed.internal,10.9.8.7")); err != nil {
		t.Fatalf("both allowed: %v", err)
	}
}

func TestMySQLIsHeldToOneStatement(t *testing.T) {
	config, err := mysql.ParseConfig("svc:pw@tcp(db.internal:3306)/crm?multiStatements=true&allowAllFiles=true&interpolateParams=true")
	if err != nil {
		t.Fatal(err)
	}
	hardenMySQL(config)
	if config.MultiStatements {
		t.Fatal("multiStatements was kept")
	}
}
