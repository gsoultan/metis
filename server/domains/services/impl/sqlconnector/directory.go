package sqlconnector

import (
	"context"
	"fmt"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/caduceus/wire"
)

// PreparePostgres readies a connection string a project's administrator wrote
// for a read of another database, outside a lookup: a People directory sync.
//
// The same rules as a lookup's connection. The hosts the string can reach,
// fallbacks and hostaddr included, must be ones the operator allows under
// METIS_SQL_LOOKUP_ALLOWED_HOSTS, when that is set; a query runs over the
// extended protocol, so one query is one statement; and every transaction is
// read-only by default. applicationName names the work in pg_stat_activity, when the string
// does not.
func PreparePostgres(dsn, applicationName string) (*wire.Config, error) {
	config, err := wire.ParseConfig(dsn)
	if err != nil {
		return nil, errUnreadableConnection
	}
	if err := permitPostgres(config, resolveHostPolicy()); err != nil {
		return nil, err
	}
	if config.RuntimeParams == nil {
		config.RuntimeParams = map[string]string{}
	}
	if config.RuntimeParams["application_name"] == "" && applicationName != "" {
		config.RuntimeParams["application_name"] = applicationName
	}
	hardenPostgres(config)
	return config, nil
}

// ConnectPostgres opens one connection with a configuration PreparePostgres
// returned, keeping no prepared statement on the server.
func ConnectPostgres(ctx context.Context, config *wire.Config) (*caduceus.Conn, error) {
	return caduceus.ConnectConfig(ctx, config, postgresOptions)
}

// RefuseOwnPostgres refuses a connection whose login can see Metis's own
// tables, the check a lookup's pool makes before its first query. See
// refuseOwnDatabase for why it asks the database rather than comparing
// addresses.
func RefuseOwnPostgres(ctx context.Context, conn *caduceus.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var visible int
	if err := conn.QueryRow(ctx, ownTablesProbe).Scan(&visible); err != nil {
		return fmt.Errorf("could not confirm the database is not Metis's own, so it was not used: %w", err)
	}
	if visible > 0 {
		return errOwnDatabase
	}
	return nil
}

// StatementTimeout is the statement that ends a PostgreSQL query running
// longer than milliseconds, inside the current transaction only.
func StatementTimeout(milliseconds int64) string {
	return fmt.Sprintf(postgresStatementTimeout, milliseconds)
}
