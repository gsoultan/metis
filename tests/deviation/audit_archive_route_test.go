package deviation_test

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/auditentry"
	"github.com/gsoultan/metis/tests/testutils"
	"github.com/gsoultan/storm/v2/runtime"
)

// An organization's archived audit log is listed, opened and exported by its
// administrators, and the live log says from when on it holds entries.
func TestAnOrganizationsArchivedAuditLogIsReadByItsAdministrators(t *testing.T) {
	h := newDeviationHarness(t)
	admin := h.signIn(t, "boss", entities.RoleAdmin)
	reader := h.signIn(t, "reader", entities.RoleUser)
	stranger := h.signInElsewhere(t, "stranger", entities.RoleAdmin)

	old := time.Now().UTC().AddDate(-2, 0, 0)
	ins := auditentry.Create()
	ins.SetID(uuid.Must(uuid.NewV7()))
	ins.SetCreatedAt(old)
	ins.SetUpdatedAt(old)
	ins.SetProjectID(h.projID)
	ins.SetInstanceID(uuid.Nil)
	ins.SetType("organization_changed")
	ins.SetMessage("changed")
	ins.SetNarrative("=SUM(A1) boss changed the organization")
	ins.SetData(runtime.JSON("{}"))
	ins.SetActor("boss")
	if _, err := ins.Insert(t.Context(), testutils.Executor(h.db)); err != nil {
		t.Fatalf("seed an old entry: %v", err)
	}
	if _, err := h.repo.AuditArchive().Archive(entities.WithSystemContext(t.Context()), entities.AuditArchiveScope{
		Before: entities.AuditArchiveBefore(time.Now(), 13), Organizations: map[uuid.UUID]uuid.UUID{h.projID: h.orgID},
	}); err != nil {
		t.Fatalf("archive: %v", err)
	}

	const list = "/api/v1/audit/archive"
	if status, body := h.do(t, http.MethodGet, "", list, nil); status != http.StatusUnauthorized {
		t.Errorf("the archive read signed out answered %d (%s), want 401", status, body)
	}
	if status, body := h.do(t, http.MethodGet, reader, list, nil); status != http.StatusForbidden {
		t.Errorf("the archive read by a user answered %d (%s), want 403", status, body)
	}
	status, body := h.do(t, http.MethodGet, admin, list, nil)
	if status != http.StatusOK {
		t.Fatalf("the archive read by an administrator answered %d (%s)", status, body)
	}
	var parts struct {
		Parts []entities.AuditArchivePart `json:"parts"`
	}
	if err := json.Unmarshal([]byte(body), &parts); err != nil || len(parts.Parts) != 1 || parts.Parts[0].Entries != 1 {
		t.Fatalf("the archive lists %s (%v), want one part of one entry", body, err)
	}
	part := parts.Parts[0].ID.String()

	if status, body := h.do(t, http.MethodGet, stranger, list, nil); status != http.StatusOK || strings.Contains(body, part) {
		t.Errorf("another organization's administrator read %d (%s), want an archive without this part", status, body)
	}
	if status, body := h.do(t, http.MethodGet, stranger, list+"/"+part, nil); status == http.StatusOK {
		t.Errorf("another organization's administrator opened the part: %s", body)
	}
	if status, _ := h.do(t, http.MethodGet, admin, list+"/not-an-id", nil); status != http.StatusBadRequest {
		t.Errorf("opening a part that is not an id answered %d, want 400", status)
	}

	status, body = h.do(t, http.MethodGet, admin, list+"/"+part, nil)
	if status != http.StatusOK || !strings.Contains(body, "boss changed the organization") {
		t.Errorf("opening the part answered %d (%s), want its entry", status, body)
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+list+"/"+part+"/csv", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+admin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/csv") ||
		!strings.Contains(res.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("the export answered %d %q %q (%s)", res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Disposition"), raw)
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][3] != "boss" || !strings.HasPrefix(rows[1][9], "'=") {
		t.Errorf("the export is %q (%v), want a header and the entry, its narrative kept from reading as a formula", rows, err)
	}

	status, body = h.do(t, http.MethodGet, admin, "/api/v1/audit/operations", nil)
	if status != http.StatusOK || !strings.Contains(body, `"archived_before"`) {
		t.Errorf("the audit log answered %d (%s), want it to say from when it holds entries", status, body)
	}
}
