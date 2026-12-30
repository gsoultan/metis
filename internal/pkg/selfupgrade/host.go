package selfupgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/caduceus/wire"

	"github.com/gsoultan/metis/internal/pkg/releasecheck"
)

// The real host: GitHub for downloads, the package manager, the init system,
// the server's own probes and PostgreSQL.

// maxAsset bounds one download. A package is tens of megabytes; anything near
// this is not one of ours.
const maxAsset = 512 << 20

// GitHubReleases downloads release files over HTTPS.
type GitHubReleases struct {
	Client *http.Client
	// Base is where the release's files are published: the distribution's
	// DownloadBase, or a test's server.
	Base string
}

func (g GitHubReleases) Asset(ctx context.Context, tag, name string) ([]byte, error) {
	// The tag goes into a URL path, so only a release tag is accepted.
	if _, ok := releasecheck.CompareTags(tag, tag); !ok || strings.ContainsAny(name, "/\\?#") {
		return nil, fmt.Errorf("%q / %q is not a release file", tag, name)
	}
	if g.Base == "" {
		return nil, errors.New("no release download address to fetch from")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.Base+url.PathEscape(tag)+"/"+url.PathEscape(name), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "metis-upgrade")
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s of %s: %w", name, tag, err)
	}
	defer closing(resp.Body, "a download")
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s of %s: %s", name, tag, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAsset+1))
	if err != nil {
		return nil, fmt.Errorf("download %s of %s: %w", name, tag, err)
	}
	if len(body) > maxAsset {
		return nil, fmt.Errorf("%s of %s is larger than any metis release file", name, tag)
	}
	return body, nil
}

// ExecProbe asks the package manager's own database whether package pkg is
// installed.
func ExecProbe(ctx context.Context, pkg string) Probe {
	return func(f Format) bool {
		name, args := QueryCommand(f, pkg)
		if _, err := exec.LookPath(name); err != nil {
			return false
		}
		return exec.CommandContext(ctx, name, args...).Run() == nil // #nosec G204 -- fixed commands from QueryCommand
	}
}

// PackageHost installs with the package manager and drives the service with
// the init system its format ships a unit for: OpenRC on Alpine, systemd
// everywhere else.
type PackageHost struct {
	Format Format
	// Service is the service the package installs, named as the package is.
	Service string
}

func (h PackageHost) Install(ctx context.Context, path string) error {
	name, args, err := InstallCommand(h.Format, path)
	if err != nil {
		return err
	}
	return runCommand(ctx, name, args...)
}

func (h PackageHost) Stop(ctx context.Context) error { return h.service(ctx, "stop") }

func (h PackageHost) Start(ctx context.Context) error { return h.service(ctx, "start") }

func (h PackageHost) service(ctx context.Context, verb string) error {
	if h.Format == FormatAPK {
		return runCommand(ctx, "rc-service", h.Service, verb)
	}
	return runCommand(ctx, "systemctl", verb, h.Service+".service")
}

func runCommand(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput() // #nosec G204 -- the command and its arguments are built in this package
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if len(detail) > 2000 {
			detail = detail[len(detail)-2000:]
		}
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, detail)
	}
	return nil
}

// LocalServer asks the server on this host over its health probes.
type LocalServer struct {
	Client *http.Client
	// Base is http://host:port, from ProbeBase.
	Base string
}

// ProbeBase turns the address the server listens on into one to call it on:
// a wildcard listener is reached on loopback.
func ProbeBase(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("METIS_HTTP_ADDRESS %q is not host:port: %w", listen, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port), nil
}

func (s LocalServer) Version(ctx context.Context) (string, error) {
	resp, err := s.get(ctx, "/healthz")
	if err != nil {
		return "", err
	}
	defer closing(resp.Body, "/healthz")
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("/healthz answered %s", resp.Status)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
		return "", fmt.Errorf("/healthz: %w", err)
	}
	if body.Version == "" {
		return "", errors.New("/healthz does not say which version is running")
	}
	return body.Version, nil
}

func (s LocalServer) Ready(ctx context.Context) bool {
	resp, err := s.get(ctx, "/readyz")
	if err != nil {
		return false
	}
	defer closing(resp.Body, "/readyz")
	return resp.StatusCode == http.StatusOK
}

func (s LocalServer) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+path, nil)
	if err != nil {
		return nil, err
	}
	return s.Client.Do(req)
}

// Postgres is the installation's database.
type Postgres struct {
	DSN string
}

func (p Postgres) SchemaVersion(ctx context.Context) (int64, error) {
	var v int64
	err := p.query(ctx, func(c *caduceus.Conn) error {
		return c.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	})
	return v, err
}

// Instances counts every row, deleted or archived, so any that went missing
// across the restart show.
func (p Postgres) Instances(ctx context.Context) (int64, error) {
	var n int64
	err := p.query(ctx, func(c *caduceus.Conn) error {
		return c.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM process_instances) + (SELECT COUNT(*) FROM archived_instances)`).Scan(&n)
	})
	return n, err
}

// Migrating reads pg_locks for a lock another session holds on
// schema_migrations. A migration holds it exclusively for as long as its step
// runs, which on a large table is longer than any probe waits; a plain read of
// the table holds it for a moment. Either way the schema is being worked on.
func (p Postgres) Migrating(ctx context.Context) (bool, error) {
	var held bool
	err := p.query(ctx, func(c *caduceus.Conn) error {
		return c.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM pg_locks
			WHERE relation = to_regclass('schema_migrations') AND granted AND pid <> pg_backend_pid())`).Scan(&held)
	})
	return held, err
}

func (p Postgres) query(ctx context.Context, fn func(*caduceus.Conn) error) error {
	conn, err := caduceus.Connect(ctx, p.DSN, caduceus.Options{})
	if err != nil {
		return fmt.Errorf("connect to the database: %w", err)
	}
	// A read that worked and a connection that would not close is still a
	// failed read: the upgrade acts on nothing it is unsure of.
	return errors.Join(fn(conn), conn.Close(ctx))
}

// ErrNoPgDump is a host without pg_dump to take the pre-upgrade backup with.
var ErrNoPgDump = errors.New("pg_dump is not installed; install the PostgreSQL client tools so the upgrade can take a backup first")

// PgDumpError is pg_dump exiting with an error, with what it printed, so the
// Upgrades page can say why in pg_dump's own words.
type PgDumpError struct {
	Err    error
	Output string
}

func (e *PgDumpError) Error() string { return fmt.Sprintf("pg_dump: %v: %s", e.Err, e.Output) }

func (e *PgDumpError) Unwrap() error { return e.Err }

// ErrNoPgRestore is a host with pg_dump and without pg_restore, which reads
// the backup back. A backup this host cannot restore is not taken as one.
var ErrNoPgRestore = errors.New("pg_restore is not installed; install the PostgreSQL client tools so the backup can be checked and restored")

// UnreadableBackupError is a dump pg_dump wrote and pg_restore cannot read:
// cut short by a full disk, or damaged on the way.
type UnreadableBackupError struct {
	Err    error
	Output string
}

func (e *UnreadableBackupError) Error() string {
	return fmt.Sprintf("pg_restore cannot read the backup: %v: %s", e.Err, e.Output)
}

func (e *UnreadableBackupError) Unwrap() error { return e.Err }

// Backup runs pg_dump in its custom format, which pg_restore reads, then has
// pg_restore read it all back: a dump cut short, by a full disk
// or anything else, fails there rather than being kept as the way back. The
// connection goes to pg_dump in its environment, never on its command line,
// where every user on the host could read the password.
func (p Postgres) Backup(ctx context.Context, path string) (int64, error) {
	if err := p.CheckTools(); err != nil {
		return 0, err
	}
	env, err := libpqEnvironment(p.DSN)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return 0, fmt.Errorf("create the backup folder: %w", err)
	}
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--file="+path) // #nosec G204 -- the path is built by the plan
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		removing(path)
		return 0, &PgDumpError{Err: err, Output: strings.TrimSpace(string(out))}
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return 0, err
	}
	if err := checkDump(ctx, path); err != nil {
		removing(path)
		return 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// checkDump has pg_restore read the whole dump back as a script it throws
// away: every table's data is decompressed, so a file that ends early fails
// here. Listing the contents alone would not notice, because the list is
// written at the front. It needs no connection.
func checkDump(ctx context.Context, path string) error {
	cmd := exec.CommandContext(ctx, "pg_restore", "--file="+os.DevNull, path) // #nosec G204 -- the path is built by the plan
	var out strings.Builder
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return &UnreadableBackupError{Err: err, Output: strings.TrimSpace(out.String())}
	}
	return nil
}

// CheckTools finds pg_dump, which takes the backup, and pg_restore and psql,
// which read it back and restore it. All three come with the PostgreSQL client
// tools.
func (Postgres) CheckTools() error {
	for _, tool := range []struct {
		name    string
		missing error
	}{{"pg_dump", ErrNoPgDump}, {"pg_restore", ErrNoPgRestore}, {"psql", ErrNoPsql}} {
		if _, err := exec.LookPath(tool.name); err != nil {
			return tool.missing
		}
	}
	return nil
}

// libpqEnvironment is a connection string as libpq's PG* variables.
func libpqEnvironment(dsn string) ([]string, error) {
	cfg, err := wire.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("the database connection string does not parse: %w", err)
	}
	env := []string{
		"PGHOST=" + cfg.Host,
		fmt.Sprintf("PGPORT=%d", cfg.Port),
		"PGUSER=" + cfg.User,
		"PGPASSWORD=" + cfg.Password,
		"PGDATABASE=" + cfg.Database,
	}
	if mode := sslMode(dsn); mode != "" {
		env = append(env, "PGSSLMODE="+mode)
	}
	return env, nil
}

// sslMode is the sslmode a connection string names, in either of its forms.
func sslMode(dsn string) string {
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		return u.Query().Get("sslmode")
	}
	for _, field := range strings.Fields(dsn) {
		if value, ok := strings.CutPrefix(field, "sslmode="); ok {
			return strings.Trim(value, `'"`)
		}
	}
	return ""
}
