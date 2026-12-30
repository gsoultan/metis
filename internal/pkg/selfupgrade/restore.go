package selfupgrade

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/gsoultan/caduceus"
)

// ErrNoPsql is a host without psql, which runs the restore in one
// transaction.
var ErrNoPsql = errors.New("psql is not installed; install the PostgreSQL client tools so a failed upgrade can restore its backup")

// maxRestoreSaid bounds how much of psql's output an error repeats.
const maxRestoreSaid = 2000

// Restore puts the dump at path back, in one transaction, so a restore that
// fails part way leaves the database as the failed upgrade left it.
//
// pg_restore --clean drops and recreates every object the dump holds, but a
// table a migration created after the dump is not in it and would survive,
// and the next upgrade's migration would then find it already there. So the
// tables in the dumped schemas that the dump does not hold are dropped first,
// in the same transaction. The script is streamed from pg_restore to psql,
// never held whole, and the connection goes in their environment.
func (p Postgres) Restore(ctx context.Context, path string) error {
	if err := p.CheckTools(); err != nil {
		return err
	}
	env, err := libpqEnvironment(p.DSN)
	if err != nil {
		return err
	}
	dumped, err := dumpedTables(ctx, path)
	if err != nil {
		return err
	}
	live, err := p.liveTables(ctx, dumped.schemas())
	if err != nil {
		return err
	}
	var drops strings.Builder
	for _, t := range live {
		if !dumped.has(t) {
			fmt.Fprintf(&drops, "DROP TABLE IF EXISTS %s.%s CASCADE;\n", quoteIdent(t.schema), quoteIdent(t.name))
		}
	}

	script := exec.CommandContext(ctx, "pg_restore", "--clean", "--if-exists", "--file=-", path) // #nosec G204 -- the path is built by the plan
	var scriptErr bytes.Buffer
	script.Stderr = &scriptErr
	out, err := script.StdoutPipe()
	if err != nil {
		return err
	}
	apply := exec.CommandContext(ctx, "psql", "--no-psqlrc", "--quiet", "--single-transaction", "--set=ON_ERROR_STOP=1", "--file=-") // #nosec G204 -- fixed arguments
	apply.Env = append(os.Environ(), env...)
	apply.Stdin = io.MultiReader(strings.NewReader(drops.String()), out)
	apply.Stdout = io.Discard
	var applyErr bytes.Buffer
	apply.Stderr = &applyErr
	if err := script.Start(); err != nil {
		return fmt.Errorf("pg_restore: %w", err)
	}
	runErr := apply.Run()
	// psql that stopped early leaves pg_restore writing into a closed pipe;
	// its own error then says nothing more than psql's.
	waitErr := script.Wait()
	switch {
	case runErr != nil:
		return fmt.Errorf("psql: %w: %s", runErr, tail(applyErr.String()))
	case waitErr != nil:
		return fmt.Errorf("pg_restore: %w: %s", waitErr, tail(scriptErr.String()))
	}
	return nil
}

type table struct{ schema, name string }

type tableSet []table

func (s tableSet) has(t table) bool { return slices.Contains(s, t) }

func (s tableSet) schemas() []string {
	var out []string
	for _, t := range s {
		if !slices.Contains(out, t.schema) {
			out = append(out, t.schema)
		}
	}
	return out
}

// dumpedTables reads the tables in the dump's table of contents. A line of
// pg_restore --list for a table reads "215; 1259 16390 TABLE public jobs metis".
func dumpedTables(ctx context.Context, path string) (tableSet, error) {
	cmd := exec.CommandContext(ctx, "pg_restore", "--list", path) // #nosec G204 -- the path is built by the plan
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, &UnreadableBackupError{Err: err, Output: strings.TrimSpace(stderr.String())}
	}
	return parseTableList(raw), nil
}

func parseTableList(raw []byte) tableSet {
	var tables tableSet
	lines := bufio.NewScanner(bytes.NewReader(raw))
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		// id; tableoid oid TABLE schema name owner
		if len(fields) >= 7 && fields[3] == "TABLE" && fields[4] != "DATA" {
			tables = append(tables, table{schema: fields[4], name: fields[5]})
		}
	}
	return tables
}

// liveTables lists the tables in schemas as the database holds them now.
func (p Postgres) liveTables(ctx context.Context, schemas []string) ([]table, error) {
	var listed string
	err := p.query(ctx, func(c *caduceus.Conn) error {
		return c.QueryRow(ctx, `SELECT COALESCE(string_agg(schemaname || E'\t' || tablename, E'\n'), '') FROM pg_tables`).Scan(&listed)
	})
	if err != nil {
		return nil, err
	}
	var out []table
	for line := range strings.Lines(listed) {
		schema, name, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		if ok && slices.Contains(schemas, schema) {
			out = append(out, table{schema: schema, name: name})
		}
	}
	return out, nil
}

// quoteIdent quotes an identifier for SQL.
func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxRestoreSaid {
		return s[len(s)-maxRestoreSaid:]
	}
	return s
}
