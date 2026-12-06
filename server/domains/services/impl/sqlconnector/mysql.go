package sqlconnector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gsoultan/caduceus/mysql"
	mysqlstdlib "github.com/gsoultan/caduceus/mysql/stdlib"
)

// unknownSystemVariable is MySQL's error for a SET of a variable it does not
// have — which is how MariaDB answers max_execution_time.
const unknownSystemVariable = 1193

// mysqlDialect reads MySQL and MariaDB.
type mysqlDialect struct{}

func (mysqlDialect) label() string { return "MySQL" }

// open forces multiStatements off, which would run "SELECT 1; DELETE ..." as
// two, whatever the connection string asks for. The driver needs nothing
// else forced: it refuses every LOAD DATA LOCAL INFILE request, so the
// server, which is somebody else's, cannot ask for a file on this machine; it
// always sends values as parameters of a prepared statement rather than
// splicing them into the text; and a DATETIME always arrives as a time.
func (mysqlDialect) open(dsn string, hosts hostPolicy) (*sql.DB, error) {
	config, err := mysql.ParseConfig(dsn)
	if err != nil {
		return nil, errUnreadableConnection
	}
	if err := hosts.permit(hostOf(config.Address)); err != nil {
		return nil, err
	}
	hardenMySQL(config)
	return sql.OpenDB(mysqlstdlib.NewConnector(config)), nil
}

// hardenMySQL forces what open's note describes, whatever the connection
// string asked for.
func hardenMySQL(config *mysql.Config) {
	config.MultiStatements = false
}

// lexModes: backslash escapes are on unless NO_BACKSLASH_ESCAPES is set.
func (mysqlDialect) lexModes() []lexMode {
	return []lexMode{{backslashEscapes: true}, {backslashEscapes: false}}
}

func (mysqlDialect) placeholders() placeholderStyle {
	return placeholderStyle{
		format: func(int) string { return "?" },
		reuse:  false,
		arg:    func(_ int, value any) any { return value },
	}
}

// begin uses START TRANSACTION READ ONLY, which MySQL enforces: a write inside
// it fails. The time limit is max_execution_time, or max_statement_time on
// MariaDB, which does not know the first.
func (mysqlDialect) begin(ctx context.Context, db *sql.DB, limit time.Duration) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, fmt.Sprintf(mysqlStatementTimeout, limit.Milliseconds()))
	var mysqlErr *mysql.Error
	if errors.As(err, &mysqlErr) && mysqlErr.Code == unknownSystemVariable {
		_, err = tx.ExecContext(ctx, fmt.Sprintf(mariadbStatementTimeout, limit.Seconds()))
	}
	if err != nil {
		rollback(tx)
		return nil, err
	}
	return tx, nil
}
