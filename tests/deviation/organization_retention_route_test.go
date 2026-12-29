package deviation_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gsoultan/metis/server/domains/entities"
)

// An organization's retention periods are set over their own route, by an
// administrator of the organization, with a reason, and each change is kept.
// A shorter period waits a week; a longer one applies at once, and also
// supersedes a shorter one still waiting.
func TestAnOrganizationRetentionPeriodIsSetByAnAdministratorAndAShorterOneWaits(t *testing.T) {
	h := newDeviationHarness(t)
	const base = "/api/v1/organization/retention"
	set := base + "/read_notifications"
	history := set + "/history"

	admin := h.signIn(t, "boss", entities.RoleAdmin)
	reader := h.signIn(t, "reader", entities.RoleUser)

	if status, body := h.do(t, http.MethodPut, "", set, map[string]any{"days": 30, "reason": "x"}); status != http.StatusUnauthorized {
		t.Fatalf("setting a period signed out answered %d (%s), want 401", status, body)
	}
	if status, body := h.do(t, http.MethodPut, reader, set, map[string]any{"days": 30, "reason": "x"}); status != http.StatusForbidden {
		t.Errorf("a user setting a period answered %d (%s), want 403", status, body)
	}
	for name, body := range map[string]any{
		"no reason":         map[string]any{"days": 30},
		"no days at all":    map[string]any{"reason": "x"},
		"below the floor":   map[string]any{"days": 6, "reason": "x"},
		"too many days":     map[string]any{"days": entities.MaxRetentionPeriodDays + 1, "reason": "x"},
		"a negative period": map[string]any{"days": -1, "reason": "x"},
		"an unknown field":  map[string]any{"days": 30, "reason": "x", "set_by": "someone else"},
	} {
		if status, answer := h.do(t, http.MethodPut, admin, set, body); status != http.StatusBadRequest {
			t.Errorf("a period with %s answered %d (%s), want 400", name, status, answer)
		}
	}
	if status, body := h.do(t, http.MethodPut, admin, base+"/audit_everything", map[string]any{"days": 30, "reason": "x"}); status != http.StatusBadRequest {
		t.Errorf("a kind there is none of answered %d (%s), want 400", status, body)
	}

	// Shorter than the installation's 90 days: it waits a week.
	before := time.Now()
	if status, body := h.do(t, http.MethodPut, admin, set, map[string]any{"days": 30, "reason": "tidy inboxes"}); status != http.StatusOK {
		t.Fatalf("the administrator setting a period answered %d (%s), want 200", status, body)
	}
	setting := readRetention(t, h, reader, base, "read_notifications")
	if setting.InForce != nil || setting.Waiting == nil || *setting.Waiting.Days != 30 ||
		setting.Waiting.EffectiveAt.Before(before.Add(entities.RetentionShorteningDelay-time.Minute)) {
		t.Fatalf("after a shorter period the setting reads %+v, want it waiting a week", setting)
	}
	if setting.InstallationDays != 90 || setting.FloorDays != 7 {
		t.Errorf("the setting says the installation keeps %d days and the floor is %d, want 90 and 7", setting.InstallationDays, setting.FloorDays)
	}

	// Kept for ever is the longest there is: it applies at once, and the
	// shorter one never does.
	if status, body := h.do(t, http.MethodPut, admin, set, map[string]any{"days": 0, "reason": "legal hold on inboxes"}); status != http.StatusOK {
		t.Fatalf("keeping for ever answered %d (%s), want 200", status, body)
	}
	setting = readRetention(t, h, reader, base, "read_notifications")
	if setting.InForce == nil || *setting.InForce.Days != 0 || setting.Waiting != nil {
		t.Errorf("after keeping for ever the setting reads %+v, want it in force and nothing waiting", setting)
	}

	if status, body := h.do(t, http.MethodPut, admin, set, map[string]any{"days": nil, "reason": "back to the installation"}); status != http.StatusOK {
		t.Fatalf("returning to the installation's setting answered %d (%s), want 200", status, body)
	}
	var changes struct {
		Changes []retentionChange `json:"changes"`
	}
	readJSON(t, h, reader, history, &changes)
	if len(changes.Changes) != 3 || changes.Changes[0].Days != nil || changes.Changes[2].Reason != "tidy inboxes" {
		t.Errorf("the history reads %+v, want the three changes, newest first", changes.Changes)
	}
}

type retentionChange struct {
	Days        *int      `json:"days"`
	EffectiveAt time.Time `json:"effective_at"`
	Reason      string    `json:"reason"`
	SetBy       string    `json:"set_by"`
}

type retentionSetting struct {
	Kind             string           `json:"kind"`
	InForce          *retentionChange `json:"in_force"`
	Waiting          *retentionChange `json:"waiting"`
	InstallationDays int              `json:"installation_days"`
	FloorDays        int              `json:"floor_days"`
}

func readRetention(t *testing.T, h *deviationHarness, token, path, kind string) retentionSetting {
	t.Helper()
	var got struct {
		Settings []retentionSetting `json:"settings"`
	}
	readJSON(t, h, token, path, &got)
	for _, setting := range got.Settings {
		if setting.Kind == kind {
			return setting
		}
	}
	t.Fatalf("the settings %+v have no %s", got.Settings, kind)
	return retentionSetting{}
}

func readJSON(t *testing.T, h *deviationHarness, token, path string, into any) {
	t.Helper()
	status, body := h.do(t, http.MethodGet, token, path, nil)
	if status != http.StatusOK {
		t.Fatalf("reading %s answered %d (%s), want 200", path, status, body)
	}
	if err := json.Unmarshal([]byte(body), into); err != nil {
		t.Fatalf("read the answer %s: %v", body, err)
	}
}

// What is deleted from the archive is kept at least a year, and a variable
// history at least 30 days.
func TestTheArchiveAndTheVariableHistoryHaveTheirFloors(t *testing.T) {
	h := newDeviationHarness(t)
	admin := h.signIn(t, "boss", entities.RoleAdmin)
	for kind, floor := range map[string]int{"archived_instances": 365, "archived_audit": 365, "variable_snapshots": 30} {
		path := "/api/v1/organization/retention/" + kind
		if status, body := h.do(t, http.MethodPut, admin, path, map[string]any{"days": floor - 1, "reason": "x"}); status != http.StatusBadRequest {
			t.Errorf("%s below its floor answered %d (%s), want 400", kind, status, body)
		}
		if status, body := h.do(t, http.MethodPut, admin, path, map[string]any{"days": floor, "reason": "x"}); status != http.StatusOK {
			t.Errorf("%s at its floor answered %d (%s), want 200", kind, status, body)
		}
	}
	setting := readRetention(t, h, admin, "/api/v1/organization/retention", "archived_audit")
	if setting.InstallationDays != 0 || setting.Waiting == nil {
		t.Errorf("the archived audit log reads %+v, want the installation keeping it and the new period waiting a week", setting)
	}
}
