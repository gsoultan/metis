package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/archivedauditpart"
	"github.com/gsoultan/metis/server/repositories/store/auditentry"
	"github.com/gsoultan/metis/server/repositories/store/batchoperation"
	"github.com/gsoultan/metis/server/repositories/store/batchoperationitem"
	"github.com/gsoultan/metis/server/repositories/store/deviationrequest"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2/runtime"
)

// The audit log's months before those kept live are archived, sealed, one
// part per organization and month, with that month's finished batch
// operations and decided requests for a second administrator. Nothing about
// an instance still in the working tables goes, whatever its age, and
// nothing recent or still open does.
func TestTheRetentionPassArchivesTheAuditLogsOlderMonths(t *testing.T) {
	h := newHeldSweep(t)
	t.Setenv(envRetainAuditLiveMonths, "")
	h.keep = resolveOptInRetention()
	if h.keep.auditMonths != 13 {
		t.Fatalf("the audit log is kept live %d months by default, want 13", h.keep.auditMonths)
	}
	organization := testutils.OrgIDFrom(t, h.tenant)
	ex := testutils.Executor(h.db)
	now := time.Now()
	old := time.Date(now.Year()-2, now.Month(), 15, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-24 * time.Hour)

	live := h.finished(uuid.Nil) // still in the working tables
	gone := uuid.Must(uuid.NewV7())

	entry := func(name string, at time.Time, instance uuid.UUID, actor bool) uuid.UUID {
		t.Helper()
		ins := auditentry.Create()
		id := uuid.Must(uuid.NewV7())
		ins.SetID(id)
		ins.SetCreatedAt(at)
		ins.SetUpdatedAt(at)
		ins.SetProjectID(h.project)
		ins.SetInstanceID(instance)
		ins.SetType("node_skipped")
		ins.SetMessage(name)
		ins.SetNarrative("=" + name)
		ins.SetData(runtime.JSON("{}"))
		if actor {
			ins.SetActor("ada")
		}
		if _, err := ins.Insert(t.Context(), ex); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
		return id
	}
	archived := map[string]uuid.UUID{
		"old, of an archived instance": entry("old, of an archived instance", old, gone, true),
		"old, of no instance":          entry("old, of no instance", old.Add(time.Hour), uuid.Nil, true),
	}
	kept := map[string]uuid.UUID{
		"old, of an instance still live": entry("old, of an instance still live", old, live, true),
		"old, the engine's own":          entry("old, the engine's own", old, gone, false),
		"recent":                         entry("recent", recent, gone, true),
	}

	operation := func(status string, at time.Time) [16]byte {
		t.Helper()
		id := uuid.Must(uuid.NewV7())
		row := batchoperation.Row{ID: id, CreatedAt: at, UpdatedAt: at, ProjectID: h.project, OrganizationID: organization,
			Kind: "retry", Reason: "x", FilterStatus: "failed", RequestedBy: "ada", RequestedByID: uuid.Must(uuid.NewV7()),
			Status: status, Total: 1, Succeeded: 1}
		if _, err := batchoperation.InsertAll(t.Context(), ex, []batchoperation.Row{row}); err != nil {
			t.Fatalf("seed a batch operation: %v", err)
		}
		item := batchoperationitem.Row{ID: uuid.Must(uuid.NewV7()), CreatedAt: at, UpdatedAt: at, BatchOperationID: id,
			InstanceID: gone, Status: "succeeded"}
		if _, err := batchoperationitem.InsertAll(t.Context(), ex, []batchoperationitem.Row{item}); err != nil {
			t.Fatalf("seed a batch item: %v", err)
		}
		return id
	}
	finishedOperation := operation(string(entities.BatchCompleted), old)
	runningOperation := operation(string(entities.BatchRunning), old)

	request := func(status string, instance uuid.UUID) [16]byte {
		t.Helper()
		id := uuid.Must(uuid.NewV7())
		row := deviationrequest.Row{ID: id, CreatedAt: old, UpdatedAt: old, ProjectID: h.project,
			Kind: string(entities.DeviationRequestInstanceWaive), Status: status,
			InstanceID:  runtime.Null[[16]byte]{V: instance, Valid: true},
			RequestedBy: "ada", RequestedByID: uuid.Must(uuid.NewV7()), Reason: "x",
			Command: runtime.JSON("{}"), Plan: runtime.JSON("{}"), Fingerprint: uuid.NewString()[:8],
			ApprovedInstances: runtime.JSON("[]"), ExpiresAt: old.Add(time.Hour), Outcome: runtime.JSON("{}")}
		if _, err := deviationrequest.InsertAll(t.Context(), ex, []deviationrequest.Row{row}); err != nil {
			t.Fatalf("seed a request: %v", err)
		}
		return id
	}
	rejected := request(string(entities.DeviationRequestRejected), gone)
	rejectedOfLive := request(string(entities.DeviationRequestRejected), live)
	pending := request(string(entities.DeviationRequestPending), gone)

	h.sweep()

	for name, id := range archived {
		if n, _ := auditentry.New().IDEq(id).Count(t.Context(), ex); n != 0 {
			t.Errorf("the entry %s is still live", name)
		}
	}
	for name, id := range kept {
		if n, _ := auditentry.New().IDEq(id).Count(t.Context(), ex); n != 1 {
			t.Errorf("the entry %s was archived", name)
		}
	}
	if n, _ := batchoperation.New().IDEq(finishedOperation).Count(t.Context(), ex); n != 0 {
		t.Error("the finished batch operation is still live")
	}
	if n, _ := batchoperationitem.New().BatchOperationIDEq(finishedOperation).Count(t.Context(), ex); n != 0 {
		t.Error("the finished batch operation's results are still live")
	}
	if n, _ := batchoperation.New().IDEq(runningOperation).Count(t.Context(), ex); n != 1 {
		t.Error("a running batch operation was archived")
	}
	for name, c := range map[string]struct {
		id   [16]byte
		kept bool
	}{"rejected": {rejected, false}, "rejected, of a live instance": {rejectedOfLive, true}, "pending": {pending, true}} {
		if n, _ := deviationrequest.New().IDEq(c.id).Count(t.Context(), ex); (n == 1) != c.kept {
			t.Errorf("the request %s was kept=%v, want %v", name, n == 1, c.kept)
		}
	}

	parts, err := h.repo.AuditArchive().Parts(h.tenant, organization)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || parts[0].Month != entities.MonthStart(old) || parts[0].Part != 1 ||
		parts[0].Entries != 2 || parts[0].BatchOperations != 1 || parts[0].DeviationRequests != 1 {
		t.Fatalf("the archive is %+v, want one part of %s with 2 entries, 1 operation and 1 request", parts, entities.MonthStart(old))
	}
	part, record, err := h.repo.AuditArchive().Open(h.tenant, organization, parts[0].ID)
	if err != nil {
		t.Fatalf("open the part: %v", err)
	}
	if part.ID != parts[0].ID || len(record.Entries) != 2 || record.Entries[0].Message != "old, of an archived instance" ||
		record.Entries[0].Actor != "ada" || len(record.BatchOperations) != 1 || len(record.BatchOperations[0].Items) != 1 ||
		len(record.DeviationRequests) != 1 || record.DeviationRequests[0].ID != uuid.UUID(rejected) {
		t.Errorf("the part holds %+v", record)
	}
	var stored string
	if err := h.db.Main().QueryRow(t.Context(), `SELECT "record" FROM "archived_audit_parts" WHERE "id" = $1`, part.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) == 0 || containsAny(stored, "ada", "archived instance") {
		t.Error("the part's record is stored readable, want it sealed")
	}

	// Once the instance leaves the working tables, its old entry and request
	// go too, in a part of their own.
	if _, err := h.db.Main().Exec(t.Context(), `DELETE FROM "process_instances" WHERE "id" = $1`, []any{live}); err != nil {
		t.Fatal(err)
	}
	h.sweep()
	if n, _ := auditentry.New().IDEq(kept["old, of an instance still live"]).Count(t.Context(), ex); n != 0 {
		t.Error("an entry of an instance no longer in the working tables stayed live")
	}
	n, err := archivedauditpart.New().Where(archivedauditpart.OrganizationID.Eq(organization)).Count(t.Context(), ex)
	if err != nil || n != 2 {
		t.Errorf("the archive has %d parts (%v), want a second part for what went later", n, err)
	}
}

// Another organization reads none of an organization's archive.
func TestAnotherOrganizationCannotOpenAnArchivedAuditPart(t *testing.T) {
	h := newHeldSweep(t)
	organization := testutils.OrgIDFrom(t, h.tenant)
	theirs, _ := testutils.ScopedContext(t, h.repo)
	if _, err := h.repo.AuditArchive().Parts(theirs, organization); err == nil {
		t.Error("another organization listed this one's archived audit log")
	}
	if _, _, err := h.repo.AuditArchive().Open(theirs, organization, uuid.New()); err == nil {
		t.Error("another organization opened this one's archived audit log")
	}
	if _, err := h.repo.AuditArchive().Archive(h.tenant, entities.AuditArchiveScope{Before: time.Now(),
		Organizations: map[uuid.UUID]uuid.UUID{h.project: organization}}); err == nil {
		t.Error("a tenant's context archived every tenant's audit log")
	}
}

func TestTheAuditLogStaysLiveAtLeastThirteenMonths(t *testing.T) {
	for raw, want := range map[string]int{"": 13, "0": 0, "6": 13, "13": 13, "24": 24, "lots": 0, "-1": 0} {
		t.Setenv(envRetainAuditLiveMonths, raw)
		if got := resolveOptInRetention().auditMonths; got != want {
			t.Errorf("%s=%q keeps %d months live, want %d", envRetainAuditLiveMonths, raw, got, want)
		}
	}
	now := time.Date(2026, time.December, 29, 10, 0, 0, 0, time.UTC)
	if got, want := entities.AuditArchiveBefore(now, 13), time.Date(2025, time.November, 1, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("13 months before %s archives what is before %s, want %s", now, got, want)
	}
}

func containsAny(s string, words ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(s, w) })
}
