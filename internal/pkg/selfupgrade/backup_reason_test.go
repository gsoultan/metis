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
	fakeTool(t, bin, "pg_restore", "exit 0")
	fakeTool(t, bin, "psql", "exit 0")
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

func fakeTool(t *testing.T, bin, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a test's own script
		t.Fatal(err)
	}
}

// A host with pg_dump and no pg_restore cannot check the backup or restore
// it, so it takes none: nothing runs.
func TestBackupWithoutPgRestore(t *testing.T) {
	bin := t.TempDir()
	fakeTool(t, bin, "pg_dump", "touch ran; exit 0")
	t.Setenv("PATH", bin)
	_, err := Postgres{DSN: "postgres://metis@db/metis"}.Backup(t.Context(), filepath.Join(t.TempDir(), "x.dump"))
	if !errors.Is(err, ErrNoPgRestore) {
		t.Fatalf("err %v", err)
	}
	if reason := backupReason(err); !strings.Contains(reason, "pg_restore is not installed") {
		t.Fatalf("reason %q", reason)
	}
}

// A dump pg_dump wrote and pg_restore cannot read back, as a full disk leaves
// it, is removed rather than kept as the way back.
func TestABackupThatCannotBeReadBackIsNotKept(t *testing.T) {
	bin := t.TempDir()
	fakeTool(t, bin, "pg_dump", `for a in "$@"; do case "$a" in --file=*) printf 'PGDMP' > "${a#--file=}";; esac; done; exit 0`)
	fakeTool(t, bin, "pg_restore", "echo 'pg_restore: error: could not read from input file: end of file' >&2; exit 1")
	fakeTool(t, bin, "psql", "exit 0")
	t.Setenv("PATH", bin)
	path := filepath.Join(t.TempDir(), "backups", "pre.dump")
	_, err := Postgres{DSN: "postgres://metis@db/metis"}.Backup(t.Context(), path)
	var unreadable *UnreadableBackupError
	if !errors.As(err, &unreadable) || !strings.Contains(unreadable.Output, "end of file") {
		t.Fatalf("err %v", err)
	}
	if reason := backupReason(err); !strings.Contains(reason, "could not be read back in full") {
		t.Fatalf("reason %q", reason)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("an unreadable dump was kept: %v", err)
	}
}

func TestTheDumpedTablesAreReadFromItsList(t *testing.T) {
	list := `;
; Archive created at 2026-12-29 16:00:00 UTC
;
215; 1259 16390 TABLE public jobs metis
216; 1259 16391 SEQUENCE public jobs_id_seq metis
3400; 0 16390 TABLE DATA public jobs metis
217; 1259 16400 TABLE tenant_a schema_migrations metis
`
	got := parseTableList([]byte(list))
	want := tableSet{{"public", "jobs"}, {"tenant_a", "schema_migrations"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("tables %v, want %v", got, want)
	}
	if s := got.schemas(); len(s) != 2 || s[0] != "public" || s[1] != "tenant_a" {
		t.Fatalf("schemas %v", s)
	}
}

func TestQuoteIdent(t *testing.T) {
	if got := quoteIdent(`a"b`); got != `"a""b"` {
		t.Fatalf("%s", got)
	}
}
