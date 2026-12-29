package people_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/metis/internal/pkg/peopletoken"
	"github.com/gsoultan/metis/server/domains/entities"
)

// makeInboxApp makes an inbox app as dana, the organization's administrator.
func (w world) makeInboxApp(t *testing.T, body map[string]any) (entities.InboxApp, string) {
	t.Helper()
	code, raw := w.do(t, http.MethodPost, "/api/v1/inbox-apps", w.userToken, body)
	if code != http.StatusOK {
		t.Fatalf("make the inbox app %v: %d %s", body["name"], code, raw)
	}
	var out struct {
		App   entities.InboxApp `json:"app"`
		Token string            `json:"token"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Token, peopletoken.InboxAppPrefix) || !strings.HasPrefix(out.Token, out.App.Prefix) {
		t.Fatalf("app %+v with token %q does not look like one", out.App, out.Token)
	}
	return out.App, out.Token
}

// actAs calls a People route with an inbox app's key, for the person named.
func (w world) actAs(t *testing.T, method, path, token, who string, body any) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if who != "" {
		req.Header.Set(peopletoken.ActAsHeader, who)
	}
	rec := httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	out, _ := io.ReadAll(rec.Body)
	return rec.Code, string(out)
}

// TestAnInboxAppWorksTheInboxOfThePersonItNames: one key for the whole
// organization, each call for one named person, and each step it takes
// recorded as theirs, through the app.
func TestAnInboxAppWorksTheInboxOfThePersonItNames(t *testing.T) {
	w := newWorld(t)
	app, key := w.makeInboxApp(t, map[string]any{"name": "Approvals portal", "all_people": true, "can_claim": true, "can_complete": true})

	named := w.startTask(t, w.project, "named", entities.Node{Assignee: "ada"})
	code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", key, "ada", nil)
	if code != http.StatusOK || !listed(t, body)[named.ID] {
		t.Fatalf("the app lists ada's tasks: %d %s", code, body)
	}
	// By email, or by person id, works the same.
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", key, "ADA@example.com", nil); code != http.StatusOK {
		t.Fatalf("the app acts for ada by email: %d %s", code, body)
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/me", key, w.personID(t, "ada").String(), nil); code != http.StatusOK || !strings.Contains(body, `"ada"`) {
		t.Fatalf("the app acts for ada by id: %d %s", code, body)
	}
	if code, body := w.actAs(t, http.MethodPost, "/api/v1/people/tasks/"+named.ID.String()+"/complete", key, "ada",
		map[string]any{"variables": map[string]any{"approved": true}}); code != http.StatusOK {
		t.Fatalf("the app completes ada's task: %d %s", code, body)
	}

	// The history says who did it, and through what.
	logs, err := w.svc.GetAuditLogs(entities.WithTenantContext(t.Context(), w.tenant(t)), named.Instance.ID)
	if err != nil {
		t.Fatalf("read the instance's history: %v", err)
	}
	var completed *entities.AuditEntry
	for i := range logs {
		if logs[i].Type == "task_completed" {
			completed = &logs[i]
		}
	}
	if completed == nil {
		t.Fatalf("the history %+v has no completion", logs)
	}
	if completed.Actor != "ada" || completed.Data["via"] != "inbox app Approvals portal" || completed.Data["via_id"] != app.ID.String() ||
		!strings.Contains(completed.Narrative, "through inbox app Approvals portal") {
		t.Fatalf("the completion is recorded as %+v", *completed)
	}

	// The list shows the app, and never its key.
	code, body = w.do(t, http.MethodGet, "/api/v1/inbox-apps", w.userToken, nil)
	if code != http.StatusOK || strings.Contains(body, key) || !strings.Contains(body, app.Prefix) {
		t.Fatalf("the list of inbox apps %d %s shows the key or loses the app", code, body)
	}
}

// TestAnInboxAppIsRefusedWhatItsKeyDoesNotAllow: every way a call can be
// beyond the key is refused, with the reason.
func TestAnInboxAppIsRefusedWhatItsKeyDoesNotAllow(t *testing.T) {
	w := newWorld(t)
	people, _ := w.groupTree(t)
	// Finance and everything inside it: hana in Finance and dana in Payables,
	// never tono in Sales.
	finance, key := w.makeInboxApp(t, map[string]any{"name": "Finance inbox", "units": []string{"Finance"}, "include_inside": true, "can_claim": true})
	_, onlyFinance := w.makeInboxApp(t, map[string]any{"name": "Finance only", "units": []string{"finance"}})

	for _, who := range []string{"hana", "dana"} {
		if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", key, who, nil); code != http.StatusOK {
			t.Errorf("the finance app acts for %s: %d %s", who, code, body)
		}
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", onlyFinance, "dana", nil); code != http.StatusForbidden {
		t.Errorf("an app for Finance alone acting for dana in Payables = %d %s, want 403", code, body)
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", onlyFinance, "hana", nil); code != http.StatusOK {
		t.Errorf("an app for Finance alone acting for hana = %d %s", code, body)
	}

	for _, c := range []struct{ name, who string }{
		{"nobody named", ""},
		{"somebody outside its units", "tono"},
		{"somebody who does not exist", "zed"},
		{"a name far too long", strings.Repeat("a", 400)},
	} {
		if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", key, c.who, nil); code != http.StatusForbidden {
			t.Errorf("%s = %d %s, want 403", c.name, code, body)
		}
	}

	// It may claim but not complete, and never manage keys or reach anything else.
	pooled := w.startTask(t, w.project, "pooled", entities.Node{CandidateUsers: []*entities.User{{Username: "hana"}}})
	if code, body := w.actAs(t, http.MethodPost, "/api/v1/people/tasks/"+pooled.ID.String()+"/claim", key, "hana", nil); code != http.StatusOK {
		t.Fatalf("the finance app claims for hana: %d %s", code, body)
	}
	if code, body := w.actAs(t, http.MethodPost, "/api/v1/people/tasks/"+pooled.ID.String()+"/complete", key, "hana",
		map[string]any{"variables": map[string]any{"approved": true}}); code != http.StatusForbidden {
		t.Errorf("an app that may not complete, completing = %d %s, want 403", code, body)
	}
	if code, body := w.actAs(t, http.MethodPost, "/api/v1/people/tasks/"+pooled.ID.String()+"/claim", onlyFinance, "hana", nil); code != http.StatusForbidden {
		t.Errorf("an app that may not claim, claiming = %d %s, want 403", code, body)
	}
	for _, path := range []string{"/api/v1/people/keys", "/api/v1/people/devices"} {
		if code, body := w.actAs(t, http.MethodGet, path, key, "hana", nil); code != http.StatusForbidden {
			t.Errorf("an app on %s = %d %s, want 403", path, code, body)
		}
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/inbox-apps", key, "hana", nil); code != http.StatusUnauthorized {
		t.Errorf("an app key on the administrators' route = %d %s, want 401", code, body)
	}
	// A person may not manage inbox apps, only an administrator.
	if code, body := w.do(t, http.MethodGet, "/api/v1/inbox-apps", w.signIn(t), nil); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Errorf("a person listing inbox apps = %d %s, want 401 or 403", code, body)
	}

	// A deactivated person is refused; so is everybody once the key is revoked.
	if _, err := w.conn.Main().Exec(t.Context(), "UPDATE workflow_users SET active = false WHERE id = $1", []any{people["dana"]}); err != nil {
		t.Fatal(err)
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", key, "dana", nil); code != http.StatusForbidden {
		t.Errorf("acting for a deactivated person = %d %s, want 403", code, body)
	}
	if code, body := w.do(t, http.MethodDelete, "/api/v1/inbox-apps/"+finance.ID.String(), w.userToken, nil); code != http.StatusOK {
		t.Fatalf("revoke the finance app: %d %s", code, body)
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/tasks", key, "hana", nil); code != http.StatusUnauthorized {
		t.Errorf("a revoked key = %d %s, want 401", code, body)
	}
}

// TestAnInboxAppKeyIsRotatedAndExpires: a second key works beside the first
// until the first is revoked, and a key past its end date is refused.
func TestAnInboxAppKeyIsRotatedAndExpires(t *testing.T) {
	w := newWorld(t)
	app, first := w.makeInboxApp(t, map[string]any{"name": "Mobile", "all_people": true})
	code, raw := w.do(t, http.MethodPost, "/api/v1/inbox-apps/"+app.ID.String()+"/rotate", w.userToken, map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("rotate: %d %s", code, raw)
	}
	var rotated struct {
		App   entities.InboxApp `json:"app"`
		Token string            `json:"token"`
	}
	if err := json.Unmarshal([]byte(raw), &rotated); err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string]string{"first": first, "second": rotated.Token} {
		if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/me", key, "ada", nil); code != http.StatusOK {
			t.Errorf("the %s key after a rotation: %d %s", name, code, body)
		}
	}
	if _, err := w.conn.Main().Exec(t.Context(), "UPDATE inbox_apps SET expires_at = $1 WHERE id = $2",
		[]any{time.Now().Add(-time.Minute), rotated.App.ID}); err != nil {
		t.Fatal(err)
	}
	if code, body := w.actAs(t, http.MethodGet, "/api/v1/people/me", rotated.Token, "ada", nil); code != http.StatusUnauthorized {
		t.Errorf("an expired key = %d %s, want 401", code, body)
	}
	if code, body := w.do(t, http.MethodPost, "/api/v1/inbox-apps", w.userToken, map[string]any{"name": "No one", "units": []string{}}); code != http.StatusBadRequest {
		t.Errorf("an app for nobody = %d %s, want 400", code, body)
	}
}
