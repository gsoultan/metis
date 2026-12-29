package people_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

func (w world) keysOf(t *testing.T, session string) map[string]entities.PersonAPIKey {
	t.Helper()
	code, body := w.do(t, http.MethodGet, "/api/v1/people/keys", session, nil)
	if code != http.StatusOK {
		t.Fatalf("list keys: %d %s", code, body)
	}
	var out struct {
		Keys []entities.PersonAPIKey `json:"keys"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	byName := map[string]entities.PersonAPIKey{}
	for _, k := range out.Keys {
		byName[k.Name] = k
	}
	return byName
}

func (w world) setKeyPolicy(t *testing.T, body map[string]any) (int, string) {
	t.Helper()
	return w.do(t, http.MethodPut, "/api/v1/inbox-apps/personal-keys", w.userToken, body)
}

func within(t *testing.T, what string, at *time.Time, days int) {
	t.Helper()
	want := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	if at == nil || at.Before(want.Add(-time.Hour)) || at.After(want.Add(time.Hour)) {
		t.Errorf("%s ends at %v, want about %d days from now", what, at, days)
	}
}

// TestAPersonsOwnKeysAreShortLivedAndWorkOnlyTheirInbox: a key ends at most
// thirty days on, or sooner when asked; it reaches the person's inbox and
// nothing else; and an expired key is refused.
func TestAPersonsOwnKeysAreShortLivedAndWorkOnlyTheirInbox(t *testing.T) {
	w := newWorld(t)
	session := w.signIn(t)
	_, monthly := w.makeKey(t, session, "monthly")
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/keys", session, map[string]any{"name": "weekly", "days": 7}); code != http.StatusOK {
		t.Fatalf("a seven-day key: %d %s", code, body)
	}
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/keys", session, map[string]any{"name": "forever", "days": 365}); code != http.StatusBadRequest {
		t.Errorf("a key for a year = %d %s, want 400", code, body)
	}
	keys := w.keysOf(t, session)
	within(t, "the key made with no length", keys["monthly"].ExpiresAt, 30)
	within(t, "the seven-day key", keys["weekly"].ExpiresAt, 7)

	if code, body := w.do(t, http.MethodGet, "/api/v1/people/tasks", monthly, nil); code != http.StatusOK {
		t.Fatalf("a key lists the inbox: %d %s", code, body)
	}
	if code, body := w.do(t, http.MethodGet, "/api/v1/people/keys", monthly, nil); code != http.StatusForbidden {
		t.Errorf("a key listing the person's keys = %d %s, want 403", code, body)
	}

	if _, err := w.conn.Main().Exec(t.Context(), "UPDATE person_api_keys SET expires_at = $1 WHERE id = $2",
		[]any{time.Now().Add(-time.Minute), keys["monthly"].ID}); err != nil {
		t.Fatal(err)
	}
	if code, body := w.do(t, http.MethodGet, "/api/v1/people/tasks", monthly, nil); code != http.StatusUnauthorized {
		t.Errorf("an expired key = %d %s, want 401", code, body)
	}
}

// TestAnOrganizationSetsHowItsPeoplesKeysLive: shortening the longest life
// reaches the keys already out, and turning keys off stops every one of them
// until they are turned on again.
func TestAnOrganizationSetsHowItsPeoplesKeysLive(t *testing.T) {
	w := newWorld(t)
	session := w.signIn(t)
	_, key := w.makeKey(t, session, "portal")

	code, body := w.do(t, http.MethodGet, "/api/v1/inbox-apps/personal-keys", w.userToken, nil)
	if code != http.StatusOK {
		t.Fatalf("read the policy: %d %s", code, body)
	}
	var read struct {
		Policy entities.PersonalKeyPolicy `json:"policy"`
	}
	if err := json.Unmarshal([]byte(body), &read); err != nil {
		t.Fatal(err)
	}
	if !read.Policy.KeysOn || read.Policy.MaxDays != 30 {
		t.Fatalf("an organization that set nothing has %+v, want keys on for 30 days", read.Policy)
	}
	if code, body := w.setKeyPolicy(t, map[string]any{"keys_on": true, "max_days": 10}); code != http.StatusBadRequest {
		t.Errorf("ten days = %d %s, want 400: the choices are 7, 14 and 30", code, body)
	}
	if code, body := w.do(t, http.MethodGet, "/api/v1/inbox-apps/personal-keys", session, nil); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Errorf("a person reading the policy = %d %s, want 401 or 403", code, body)
	}

	if code, body := w.setKeyPolicy(t, map[string]any{"keys_on": true, "max_days": 7}); code != http.StatusOK {
		t.Fatalf("shorten keys to seven days: %d %s", code, body)
	}
	within(t, "the key made for thirty days, after the limit went to seven", w.keysOf(t, session)["portal"].ExpiresAt, 7)
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/keys", session, map[string]any{"name": "two weeks", "days": 14}); code != http.StatusBadRequest {
		t.Errorf("a fourteen-day key under a seven-day limit = %d %s, want 400", code, body)
	}
	// Raising the limit again does not give the old key its days back.
	if code, body := w.setKeyPolicy(t, map[string]any{"keys_on": true, "max_days": 30}); code != http.StatusOK {
		t.Fatalf("raise the limit: %d %s", code, body)
	}
	within(t, "the capped key, after the limit went back up", w.keysOf(t, session)["portal"].ExpiresAt, 7)

	if code, body := w.setKeyPolicy(t, map[string]any{"keys_on": false, "max_days": 30}); code != http.StatusOK {
		t.Fatalf("turn keys off: %d %s", code, body)
	}
	if code, body := w.do(t, http.MethodGet, "/api/v1/people/tasks", key, nil); code != http.StatusUnauthorized {
		t.Errorf("a key once keys are off = %d %s, want 401", code, body)
	}
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/keys", session, map[string]any{"name": "another"}); code != http.StatusForbidden {
		t.Errorf("making a key once keys are off = %d %s, want 403", code, body)
	}
	if code, body := w.setKeyPolicy(t, map[string]any{"keys_on": true, "max_days": 30}); code != http.StatusOK {
		t.Fatalf("turn keys on: %d %s", code, body)
	}
	if code, body := w.do(t, http.MethodGet, "/api/v1/people/tasks", key, nil); code != http.StatusOK {
		t.Errorf("the key once keys are on again = %d %s, want 200", code, body)
	}
}
