package selfupgrade

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each way the backup fails is explained on the Upgrades page in words, with
// what to do on the host when the fix is there.
func TestABackupRefusalSaysWhy(t *testing.T) {
	exit := errors.New("exit status 1")
	cases := map[string]struct {
		err  error
		want []string
	}{
		"no pg_dump": {err: ErrNoPgDump, want: []string{"pg_dump is not installed on this host", "Install the PostgreSQL client tools"}},
		"older pg_dump": {err: &PgDumpError{Err: exit, Output: "pg_dump: error: aborting because of server version mismatch\npg_dump: detail: server version: 17.2; pg_dump version: 16.6"},
			want: []string{"older than the database server (server version: 17.2; pg_dump version: 16.6)", "server's major version"}},
		"older pg_dump, old wording": {err: &PgDumpError{Err: exit, Output: "pg_dump: server version: 15.1; pg_dump version: 14.5\npg_dump: aborting because of server version mismatch"},
			want: []string{"(server version: 15.1; pg_dump version: 14.5)"}},
		"refused login": {err: &PgDumpError{Err: exit, Output: `pg_dump: error: connection to server at "db" (10.0.0.5), port 5432 failed: FATAL:  password authentication failed for user "metis"`},
			want: []string{`pg_dump said: Connection to server at "db" (10.0.0.5), port 5432 failed: FATAL:  password authentication failed for user "metis".`}},
		"killed":     {err: &PgDumpError{Err: errors.New("signal: killed")}, want: []string{"pg_dump said: It stopped with signal: killed."}},
		"empty dump": {err: nil, want: []string{"wrote an empty file"}},
		"no folder":  {err: errors.New("create the backup folder: mkdir /var/lib/metis/backups: read-only file system"), want: []string{"Create the backup folder: mkdir /var/lib/metis/backups: read-only file system."}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			reason := backupReason(c.err)
			if !strings.Contains(reason, "so the upgrade was not started") || !strings.HasSuffix(reason, ".") {
				t.Fatalf("reason %q", reason)
			}
			for _, want := range c.want {
				if !strings.Contains(reason, want) {
					t.Errorf("reason %q does not say %q", reason, want)
				}
			}
		})
	}
}

// pg_dump talking at length is cut on the page; the journal keeps all of it.
func TestALongPgDumpMessageIsCut(t *testing.T) {
	reason := backupReason(&PgDumpError{Err: errors.New("exit status 1"), Output: "pg_dump: error: " + strings.Repeat("é", 500)})
	if len(reason) > 600 || !strings.Contains(reason, "…") {
		t.Fatalf("reason is %d bytes: %q", len(reason), reason)
	}
}

// The real Backup hands pg_dump's own words back, so the page can repeat them.
func TestBackupKeepsWhatPgDumpSaid(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\necho 'pg_dump: error: aborting because of server version mismatch' >&2\necho 'pg_dump: detail: server version: 18.1; pg_dump version: 16.6' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "pg_dump"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's own script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	path := filepath.Join(t.TempDir(), "backups", "pre.dump")
	_, err := Postgres{DSN: "postgres://metis:s3cret@db:5432/metis"}.Backup(t.Context(), path)
	var dump *PgDumpError
	if !errors.As(err, &dump) || !strings.Contains(dump.Output, "server version: 18.1") {
		t.Fatalf("err %v", err)
	}
	if reason := backupReason(err); !strings.Contains(reason, "(server version: 18.1; pg_dump version: 16.6)") {
		t.Fatalf("reason %q", reason)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a failed dump was left behind: %v", err)
	}
}

// A host with no pg_dump says so, without running anything.
func TestBackupWithoutPgDump(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Postgres{DSN: "postgres://metis@db/metis"}.Backup(t.Context(), filepath.Join(t.TempDir(), "x.dump"))
	if !errors.Is(err, ErrNoPgDump) {
		t.Fatalf("err %v", err)
	}
}
