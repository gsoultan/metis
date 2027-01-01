package selfupgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/metis/internal/pkg/releasemanifest"
)

// release is one published release, as the fake download site holds it.
type release struct {
	files map[string][]byte
}

func publish(t *testing.T, tag string, schema int64) release {
	t.Helper()
	m, err := releasemanifest.Build(releasemanifest.Inputs{
		Release: tag, Converted: 50, OldestSchema: 42, ViaRelease: "v0.6.0",
		Migrations: []releasemanifest.Migration{{Version: schema, Name: "step"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var manifest bytes.Buffer
	if err := releasemanifest.Write(&manifest, m); err != nil {
		t.Fatal(err)
	}
	pkgName, err := PackageName(FormatDeb, "metis", tag, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"release.json": manifest.Bytes(),
		pkgName:        []byte("package " + tag),
	}
	var sums strings.Builder
	for name, content := range files {
		digest := sha256.Sum256(content)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(digest[:]), name)
	}
	files["checksums.txt"] = []byte(sums.String())
	files["checksums.txt.sigstore.json"] = []byte("signed " + tag)
	return release{files: files}
}

type fakeSite map[string]release

func (s fakeSite) Asset(_ context.Context, tag, name string) ([]byte, error) {
	content, ok := s[tag].files[name]
	if !ok {
		return nil, fmt.Errorf("%s has no %s", tag, name)
	}
	return content, nil
}

// fakeVerifier accepts a bundle that names the tag, as the real one accepts
// only a signature for that tag.
type fakeVerifier struct{}

func (fakeVerifier) VerifyChecksums(_, bundle []byte, tag string) error {
	if string(bundle) != "signed "+tag {
		return ErrNotVerified
	}
	return nil
}

// fakeHost is the machine: what is installed, what is running and the
// database it runs against.
type fakeHost struct {
	installed, running string
	schema             int64
	// migratesTo is the schema each version moves the database to on start.
	migratesTo map[string]int64
	// broken versions start but never answer ready.
	broken      map[string]bool
	installFail map[string]bool
	backupFail  bool
	restoreFail bool
	noTools     bool
	// backedUp is the schema and instances the backup holds.
	backedUp          int64
	backedUpInstances int64
	instances         int64
	calls             []string
	// migration, when set, is how long a version's first start spends
	// migrating before it listens: halfway it has applied the first of its
	// steps, and at the end all of them.
	migration time.Duration
	// migratingUntil is when the start under way finishes migrating.
	migratingUntil time.Time
	halfway        int64
	target         int64
}

func (h *fakeHost) Stop(context.Context) error {
	h.calls = append(h.calls, "stop")
	h.running = ""
	h.migratingUntil = time.Time{} // stopping cuts a migration off
	return nil
}

func (h *fakeHost) Start(context.Context) error {
	h.calls = append(h.calls, "start "+h.installed)
	h.running = h.installed
	to, ok := h.migratesTo[h.installed]
	if !ok || to <= h.schema {
		return nil
	}
	if h.migration > 0 {
		h.migratingUntil = time.Now().Add(h.migration)
		h.halfway, h.target = h.schema+1, to
		return nil
	}
	h.schema = to
	return nil
}

// stillMigrating moves the schema as the clock moves through a slow first
// start, and reports whether it is still under way.
func (h *fakeHost) stillMigrating() bool {
	if h.migratingUntil.IsZero() {
		return false
	}
	left := time.Until(h.migratingUntil)
	switch {
	case left <= 0:
		h.schema, h.migratingUntil = h.target, time.Time{}
		return false
	case left < h.migration/2 && h.schema < h.halfway:
		h.schema = h.halfway
	}
	return true
}

func (h *fakeHost) Install(_ context.Context, path string) error {
	version := strings.TrimPrefix(filepath.Base(filepath.Dir(path)), "")
	h.calls = append(h.calls, "install "+version)
	if h.installFail[version] {
		return errors.New("dpkg failed")
	}
	h.installed = version
	return nil
}

func (h *fakeHost) Version(context.Context) (string, error) {
	if h.running == "" || h.stillMigrating() {
		return "", errors.New("connection refused")
	}
	return h.running, nil
}

func (h *fakeHost) Ready(context.Context) bool { return h.running != "" && !h.broken[h.running] }

func (h *fakeHost) SchemaVersion(context.Context) (int64, error) {
	h.stillMigrating()
	return h.schema, nil
}

func (h *fakeHost) Migrating(context.Context) (bool, error) {
	return h.stillMigrating(), nil
}
func (h *fakeHost) Instances(context.Context) (int64, error) { return h.instances, nil }

func (h *fakeHost) Backup(context.Context, string) (int64, error) {
	h.calls = append(h.calls, "backup")
	if h.backupFail {
		return 0, errors.New("pg_dump: connection refused")
	}
	if h.running != "" {
		return 0, errors.New("backed up while metis was running")
	}
	h.backedUp, h.backedUpInstances = h.schema, h.instances
	return 1024, nil
}

func (h *fakeHost) CheckTools() error {
	if h.noTools {
		return ErrNoPgDump
	}
	return nil
}

func (h *fakeHost) Restore(context.Context, string) error {
	h.calls = append(h.calls, "restore")
	if h.restoreFail {
		return errors.New("psql: could not connect")
	}
	h.schema, h.instances = h.backedUp, h.backedUpInstances
	return nil
}

func newPlan(t *testing.T, host *fakeHost, site fakeSite, to string) *Plan {
	t.Helper()
	dir := t.TempDir()
	return &Plan{
		To: to, RequestedBy: "admin", Package: "metis", Format: FormatDeb, GOARCH: "amd64",
		Dir: filepath.Join(dir, "upgrade"), BackupDir: filepath.Join(dir, "backups"),
		StartTimeout: 50 * time.Millisecond, PollEvery: time.Millisecond,
		Releases: site, Verifier: fakeVerifier{}, Service: host, Installer: host, Server: host, Database: host,
	}
}

func standardSite(t *testing.T) fakeSite {
	return fakeSite{"v0.7.3": publish(t, "v0.7.3", 55), "v0.8.0": publish(t, "v0.8.0", 57)}
}

func runningHost() *fakeHost {
	return &fakeHost{installed: "v0.7.3", running: "v0.7.3", schema: 55, instances: 12,
		migratesTo: map[string]int64{"v0.8.0": 57}, broken: map[string]bool{}, installFail: map[string]bool{}}
}

func TestAnUpgradeThatComesUpIsDone(t *testing.T) {
	host := runningHost()
	plan := newPlan(t, host, standardSite(t), "v0.8.0")
	status, err := plan.Run(t.Context())
	if err != nil || status.Outcome != OutcomeDone {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if host.running != "v0.8.0" || status.From != "v0.7.3" || status.Backup == "" {
		t.Fatalf("running %s, status %+v", host.running, status)
	}
	want := "stop,backup,install v0.8.0,start v0.8.0"
	if got := strings.Join(host.calls, ","); got != want {
		t.Fatalf("calls %s, want %s", got, want)
	}
	saved, err := ReadStatus(filepath.Join(plan.Dir, "status.json"))
	if err != nil || saved == nil || saved.Outcome != OutcomeDone {
		t.Fatalf("status.json %+v, %v", saved, err)
	}
}

// Every refusal must leave the host as it was: nothing stopped, nothing
// installed, nothing backed up past what was asked.
func TestRefusalsChangeNothing(t *testing.T) {
	cases := map[string]struct {
		to     string
		change func(*fakeHost, fakeSite)
		want   string
	}{
		"same version":    {to: "v0.7.3", want: "already running"},
		"downgrade":       {to: "v0.7.2", want: "older than"},
		"not a release":   {to: "main", want: "not both release tags"},
		"unsigned target": {to: "v0.8.0", change: func(_ *fakeHost, s fakeSite) { delete(s["v0.8.0"].files, "checksums.txt.sigstore.json") }, want: "publishes no signature"},
		"signature for other": {to: "v0.8.0", change: func(_ *fakeHost, s fakeSite) {
			s["v0.8.0"].files["checksums.txt.sigstore.json"] = []byte("signed v0.7.3")
		}, want: "not verified"},
		"tampered package": {to: "v0.8.0", change: func(_ *fakeHost, s fakeSite) {
			s["v0.8.0"].files["metis_0.8.0_amd64.deb"] = []byte("something else")
		}, want: "does not match"},
		"manifest of another release": {to: "v0.8.0", change: func(t *fakeHost, s fakeSite) {
			// A genuine release.json from another release, listed correctly in
			// this release's checksums, still names the wrong tag.
			other := s["v0.7.3"].files["release.json"]
			old := sha256Of(s, "v0.8.0")
			s["v0.8.0"].files["release.json"] = other
			sum := sha256.Sum256(other)
			s["v0.8.0"].files["checksums.txt"] = []byte(strings.Replace(string(s["v0.8.0"].files["checksums.txt"]),
				hex.EncodeToString(old), hex.EncodeToString(sum[:]), 1))
		}, want: "describes v0.7.3"},
		"schema too old":    {to: "v0.8.0", change: func(h *fakeHost, _ fakeSite) { h.schema = 30 }, want: "start Metis v0.6.0"},
		"schema too new":    {to: "v0.8.0", change: func(h *fakeHost, _ fakeSite) { h.schema = 60 }, want: "knows changes up to 57"},
		"no rollback":       {to: "v0.8.0", change: func(_ *fakeHost, s fakeSite) { delete(s, "v0.7.3") }, want: "for a rollback"},
		"no client tools":   {to: "v0.8.0", change: func(h *fakeHost, _ fakeSite) { h.noTools = true }, want: "pg_dump is not installed"},
		"backup failed":     {to: "v0.8.0", change: func(h *fakeHost, _ fakeSite) { h.backupFail = true }, want: "backup did not complete"},
		"server not answer": {to: "v0.8.0", change: func(h *fakeHost, _ fakeSite) { h.running = "" }, want: "does not answer"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			host, site := runningHost(), standardSite(t)
			if c.change != nil {
				c.change(host, site)
			}
			before := host.running
			status, err := newPlan(t, host, site, c.to).Run(t.Context())
			if err == nil || status.Outcome != OutcomeRefused {
				t.Fatalf("outcome %s, err %v", status.Outcome, err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(c.want)) {
				t.Fatalf("error %q does not say %q", err, c.want)
			}
			// The page shows Detail, in words; the error itself is kept as Cause.
			if status.Cause != err.Error() || status.Detail == "" || !strings.HasSuffix(status.Detail, ".") {
				t.Fatalf("detail %q, cause %q, err %q", status.Detail, status.Cause, err)
			}
			// A refusal after the stop starts the same release again; nothing
			// is installed or restored.
			for _, call := range host.calls {
				if strings.HasPrefix(call, "install") || call == "restore" {
					t.Fatalf("a refused upgrade touched the host: %v", host.calls)
				}
			}
			if host.running != before {
				t.Fatalf("running changed from %q to %q", before, host.running)
			}
		})
	}
}

// A rollback target whose signature cannot be read is explained in words,
// naming both releases, with the verifier's own error kept as the cause.
func TestARefusalIsExplainedInWords(t *testing.T) {
	host, site := runningHost(), standardSite(t)
	site["v0.7.3"].files["checksums.txt.sigstore.json"] = []byte(`{"base64Signature":"..."}`)
	plan := newPlan(t, host, site, "v0.8.0")
	status, err := plan.Run(t.Context())
	if err == nil || status.Outcome != OutcomeRefused {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	want := "Before upgrading, the release running now, v0.7.3, is downloaded and checked, so the server can go back to it if v0.8.0 does not come up. " +
		"v0.7.3 was downloaded, but its signature could not be checked, so the upgrade was not started."
	if status.Detail != want {
		t.Fatalf("detail %q", status.Detail)
	}
	if !strings.HasPrefix(status.Cause, "verify v0.7.3 for a rollback: ") {
		t.Fatalf("cause %q", status.Cause)
	}
	saved, err := ReadStatus(filepath.Join(plan.Dir, "status.json"))
	if err != nil || saved.Detail != want || saved.Cause != status.Cause {
		t.Fatalf("status.json %+v, %v", saved, err)
	}
}

func TestSentence(t *testing.T) {
	tests := map[string]string{
		"v0.3.0 is already running":   "v0.3.0 is already running.",
		"the database is at schema 3": "The database is at schema 3.",
		"Already a sentence.":         "Already a sentence.",
		"":                            "",
	}
	for in, want := range tests {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func sha256Of(s fakeSite, tag string) []byte {
	sum := sha256.Sum256(s[tag].files["release.json"])
	return sum[:]
}

func TestADowngradeAskedForByNameIsAllowed(t *testing.T) {
	host := runningHost()
	host.installed, host.running = "v0.8.0", "v0.8.0"
	plan := newPlan(t, host, standardSite(t), "v0.7.3")
	plan.AllowDowngrade = true
	// The schema has not moved past what v0.7.3 reads in this fake, so the
	// only question is whether the direction check lets it through.
	status, err := plan.Run(t.Context())
	if err != nil || status.Outcome != OutcomeDone {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
}

func TestAFailureBeforeMigratingRollsBack(t *testing.T) {
	host := runningHost()
	host.migratesTo = map[string]int64{} // v0.8.0 dies before it migrates
	host.broken["v0.8.0"] = true
	status, err := newPlan(t, host, standardSite(t), "v0.8.0").Run(t.Context())
	if err == nil || status.Outcome != OutcomeRolledBack {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if host.running != "v0.7.3" || host.installed != "v0.7.3" {
		t.Fatalf("running %s, installed %s", host.running, host.installed)
	}
}

func TestAFailedInstallRollsBack(t *testing.T) {
	host := runningHost()
	host.installFail["v0.8.0"] = true
	status, err := newPlan(t, host, standardSite(t), "v0.8.0").Run(t.Context())
	if err == nil || status.Outcome != OutcomeRolledBack || host.running != "v0.7.3" {
		t.Fatalf("outcome %s, running %s, err %v", status.Outcome, host.running, err)
	}
}

// After a migration the previous release cannot read the database, so the
// backup, taken with metis stopped, is restored before it is reinstalled.
// Nothing is lost: nothing ran between the backup and the restore.
func TestAFailureAfterMigratingRestoresTheBackup(t *testing.T) {
	host := runningHost()
	host.broken["v0.8.0"] = true
	status, err := newPlan(t, host, standardSite(t), "v0.8.0").Run(t.Context())
	if err == nil || status.Outcome != OutcomeRolledBack {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if host.running != "v0.7.3" || host.schema != 55 || host.instances != 12 {
		t.Fatalf("running %s at schema %d with %d instances", host.running, host.schema, host.instances)
	}
	want := "stop,backup,install v0.8.0,start v0.8.0,stop,restore,install v0.7.3,start v0.7.3"
	if got := strings.Join(host.calls, ","); got != want {
		t.Fatalf("calls %s, want %s", got, want)
	}
	if !strings.Contains(err.Error(), "restored from "+status.Backup) {
		t.Fatalf("error %q does not say the backup was restored", err)
	}
}

// A restore that fails leaves metis stopped, the backup named, and the
// previous release not installed over a migrated database.
func TestAFailedRestoreStopsAndNamesTheBackup(t *testing.T) {
	host := runningHost()
	host.broken["v0.8.0"] = true
	host.restoreFail = true
	status, err := newPlan(t, host, standardSite(t), "v0.8.0").Run(t.Context())
	if err == nil || status.Outcome != OutcomeNeedsRestore {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if host.running != "" {
		t.Fatalf("%s is running against a migrated database", host.running)
	}
	if !strings.Contains(err.Error(), status.Backup) || !strings.Contains(err.Error(), "could not be put back automatically") {
		t.Fatalf("error %q does not name the backup", err)
	}
	for _, call := range host.calls {
		if call == "install v0.7.3" {
			t.Fatal("the previous release was reinstalled over a migrated database")
		}
	}
}

// A restore that leaves another database than the one backed up is not
// served: the previous release is not started on it.
func TestARestoreThatDoesNotMatchIsNotServed(t *testing.T) {
	host := runningHost()
	host.broken["v0.8.0"] = true
	plan := newPlan(t, host, standardSite(t), "v0.8.0")
	db := &lossyRestore{fakeHost: host}
	plan.Database = db
	status, err := plan.Run(t.Context())
	if err == nil || status.Outcome != OutcomeNeedsRestore || host.running != "" {
		t.Fatalf("outcome %s, running %q, err %v", status.Outcome, host.running, err)
	}
	if !strings.Contains(err.Error(), "holds 11 instances, not 12") {
		t.Fatalf("error %q", err)
	}
}

type lossyRestore struct{ *fakeHost }

func (l *lossyRestore) Restore(ctx context.Context, path string) error {
	err := l.fakeHost.Restore(ctx, path)
	l.instances--
	return err
}

func TestLostInstancesAreReported(t *testing.T) {
	host := runningHost()
	site := standardSite(t)
	plan := newPlan(t, host, site, "v0.8.0")
	plan.Database = &shrinking{fakeHost: host}
	status, err := plan.Run(t.Context())
	if err != nil || status.Outcome != OutcomeDone || !strings.Contains(status.Detail, "12 instances were counted before and 11 after") {
		t.Fatalf("outcome %s, detail %q, err %v", status.Outcome, status.Detail, err)
	}
}

type shrinking struct {
	*fakeHost
	counted int
}

func (s *shrinking) Instances(context.Context) (int64, error) {
	s.counted++
	if s.counted > 1 {
		return 11, nil
	}
	return 12, nil
}

func TestTwoUpgradesNeverOverlap(t *testing.T) {
	dir := t.TempDir()
	unlock, err := lock(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := lock(filepath.Join(dir, "lock")); err == nil {
		t.Fatal("a second lock was taken while the first was held")
	}
}

// A first start that migrates for longer than StartTimeout is not a failure
// while the schema moves or a migration holds its lock. Stopping it there
// would cut the migration off half way and leave a database no release reads.
func TestALongMigrationIsWaitedFor(t *testing.T) {
	host := runningHost()
	host.migration = 300 * time.Millisecond // six times StartTimeout
	plan := newPlan(t, host, standardSite(t), "v0.8.0")
	plan.MigrateTimeout = 10 * time.Second
	status, err := plan.Run(t.Context())
	if err != nil || status.Outcome != OutcomeDone {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if host.schema != 57 {
		t.Fatalf("schema %d, want 57", host.schema)
	}
	var names []string
	for _, step := range status.Steps {
		names = append(names, step.Name)
	}
	want := "verified,planned,stopped,backed up,installed,migrating,started,migrated,counted"
	if got := strings.Join(names, ","); got != want {
		t.Fatalf("steps %s, want %s", got, want)
	}
}

// A migration still running at MigrateTimeout is stopped, and the backup is
// the way back, as for any start that fails after the schema moved.
func TestAMigrationPastItsLimitIsRestored(t *testing.T) {
	host := runningHost()
	host.migration = 400 * time.Millisecond // halfway after 200ms
	plan := newPlan(t, host, standardSite(t), "v0.8.0")
	plan.MigrateTimeout = 300 * time.Millisecond
	status, err := plan.Run(t.Context())
	if err == nil || status.Outcome != OutcomeRolledBack {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if !strings.Contains(err.Error(), "still starting after") || !strings.Contains(err.Error(), status.Backup) {
		t.Fatalf("error %q does not say it ran out of time and name the backup", err)
	}
	if host.running != "v0.7.3" || host.schema != 55 {
		t.Fatalf("running %s at schema %d after a cut-off migration", host.running, host.schema)
	}
}

// Without progress, StartTimeout still decides, however long MigrateTimeout is.
func TestAStartWithoutProgressStillFailsAtStartTimeout(t *testing.T) {
	host := runningHost()
	host.migratesTo = map[string]int64{}
	host.broken["v0.8.0"] = true
	plan := newPlan(t, host, standardSite(t), "v0.8.0")
	plan.MigrateTimeout = time.Hour
	began := time.Now()
	status, err := plan.Run(t.Context())
	if err == nil || status.Outcome != OutcomeRolledBack {
		t.Fatalf("outcome %s, err %v", status.Outcome, err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("a start with no progress was waited on for %s", took)
	}
}

func TestThePlannedStepNamesTheChanges(t *testing.T) {
	m, err := releasemanifest.Build(releasemanifest.Inputs{
		Release: "v0.9.0", Converted: 50, OldestSchema: 42, ViaRelease: "v0.6.0",
		Migrations: []releasemanifest.Migration{
			{Version: 51, Name: "a"}, {Version: 52, Name: "b"}, {Version: 53, Name: "c"},
			{Version: 54, Name: "d"}, {Version: 55, Name: "e"}, {Version: 56, Name: "f"}, {Version: 57, Name: "g"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[int64]string{
		0:  "the database is empty and v0.9.0 creates it at schema 57",
		57: "the database is at schema 57 and v0.9.0 changes nothing in it",
		56: "the database is at schema 56; v0.9.0 applies 1 change at its first start, after the backup: 57 g",
		50: "the database is at schema 50; v0.9.0 applies 7 changes at its first start, after the backup: 51 a, 52 b, 53 c, 54 d, 55 e, and 2 more",
	}
	for schema, want := range cases {
		if got := plannedDetail(m, schema); got != want {
			t.Errorf("schema %d: %q, want %q", schema, got, want)
		}
	}
	if got, want := migratingDetail(m, 50, 53), "schema 53 (c), 3 of 7 changes applied"; got != want {
		t.Errorf("migrating: %q, want %q", got, want)
	}
}
