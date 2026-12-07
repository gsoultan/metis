package sqlconnector

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/caduceus/stdlib"
	"github.com/gsoultan/caduceus/wire"
)

// postgresDialect reads PostgreSQL.
type postgresDialect struct{}

func (postgresDialect) label() string { return "PostgreSQL" }

// open runs every query over the extended protocol, which runs exactly one
// statement per query: caduceus sends a query that way whatever the
// connection string says, so "SELECT 1; DELETE ..." is refused by the server
// rather than run as two. No statement is kept on the server between
// queries, so a pooler in transaction mode still works.
//
// Every transaction on these connections is read-only by default as well as
// being begun read-only, so the protection does not rest on one statement.
func (postgresDialect) open(dsn string, hosts hostPolicy) (*sql.DB, error) {
	config, err := wire.ParseConfig(dsn)
	if err != nil {
		return nil, errUnreadableConnection
	}
	if err := permitPostgres(config, hosts); err != nil {
		return nil, err
	}
	hardenPostgres(config)
	return stdlib.OpenDB(config, postgresOptions), nil
}

// postgresOptions keeps no prepared statement on the server: what a pooler
// in transaction mode needs, and a lookup's queries are not hot enough to
// miss the cache.
var postgresOptions = caduceus.Options{StatementCacheCapacity: -1}

// permitPostgres holds every address the connection may dial to the host
// policy: the host, the address hostaddr gives for it, which is what is
// dialled when it is set, and each fallback's.
func permitPostgres(config *wire.Config, hosts hostPolicy) error {
	reached := []string{config.Host}
	if config.HostAddr != "" {
		reached = append(reached, config.HostAddr)
	}
	for _, fallback := range config.Fallbacks {
		reached = append(reached, fallback.Host)
		if fallback.HostAddr != "" {
			reached = append(reached, fallback.HostAddr)
		}
	}
	return hosts.permit(reached...)
}

// hardenPostgres forces what open's note describes, whatever the connection
// string asked for.
func hardenPostgres(config *wire.Config) {
	if config.RuntimeParams == nil {
		config.RuntimeParams = map[string]string{}
	}
	config.RuntimeParams["default_transaction_read_only"] = "on"
	if config.RuntimeParams["application_name"] == "" {
		config.RuntimeParams["application_name"] = applicationName
	}
}

// lexModes: standard_conforming_strings is on by default, so a backslash is
// ordinary in a string; it was not always, and E” strings still escape.
func (postgresDialect) lexModes() []lexMode {
	return []lexMode{{backslashEscapes: false}, {backslashEscapes: true}}
}

func (postgresDialect) placeholders() placeholderStyle {
	return placeholderStyle{
		format: func(ordinal int) string { return fmt.Sprintf("$%d", ordinal) },
		reuse:  true,
		arg:    func(_ int, value any) any { return value },
	}
}

func (postgresDialect) begin(ctx context.Context, db *sql.DB, limit time.Duration) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(postgresStatementTimeout, limit.Milliseconds())); err != nil {
		rollback(tx)
		return nil, err
	}
	return tx, nil
}
