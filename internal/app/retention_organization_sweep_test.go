package app

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/store/notification"
	"github.com/gsoultan/metis/tests/testutils"
)

// An organization's period is the one its rows are swept on, in place of the
// installation's: longer, so they stay, or shorter, so they go sooner. The
// installation here keeps finished instances 30 days and read notifications
// 90.
func TestTheRetentionPassSweepsAnOrganizationOnItsOwnPeriods(t *testing.T) {
	h := newHeldSweep(t)
	t.Setenv(envRetainReadNotificationsDays, "")
	t.Setenv(envRetainUnreadNotificationsDays, "")
	h.keep = resolveOptInRetention()

	var organization uuid.UUID
	if err := h.db.Main().QueryRow(t.Context(), `SELECT "organization_id" FROM "projects" WHERE "id" = $1`, h.project).Scan(&organization); err != nil {
		t.Fatalf("read the project's organization: %v", err)
	}
	set := func(kind entities.RetentionKind, days int, effective time.Time) {
		t.Helper()
		if _, err := h.repo.OrganizationRetention().Set(h.tenant, entities.OrganizationRetention{
			Organization: &entities.Organization{ID: organization}, Kind: kind, Days: &days,
			EffectiveAt: effective, Reason: "test", SetBy: "boss",
		}); err != nil {
			t.Fatalf("set %s: %v", kind, err)
		}
	}
	now := time.Now()
	// Kept for ever, in force: the 60-day-old instance stays.
	set(entities.RetentionFinishedInstances, 0, now.Add(-time.Hour))
	// Read notifications kept 14 days, in force; a shorter 7 still waiting.
	set(entities.RetentionReadNotifications, 14, now.Add(-time.Hour))
	set(entities.RetentionReadNotifications, 7, now.Add(entities.RetentionShorteningDelay))

	instance := h.finished(uuid.Nil)
	notifications := map[string]struct {
		age  time.Duration
		kept bool
	}{
		"read, 20 days old": {age: 20 * day},
		"read, 10 days old": {age: 10 * day, kept: true},
	}
	ids := map[string]uuid.UUID{}
	for name, c := range notifications {
		row := notification.Create()
		id := uuid.Must(uuid.NewV7())
		row.SetID(id)
		row.SetUserID("ada")
		row.SetType("task_assignment")
		row.SetTitle(name)
		row.SetMessage(name)
		row.SetIsRead(true)
		row.SetProjectID(h.project)
		row.SetCreatedAt(now.Add(-c.age))
		row.SetUpdatedAt(now.Add(-c.age))
		if _, err := row.Insert(t.Context(), testutils.Executor(h.db)); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
		ids[name] = id
	}

	h.sweep()

	if !h.left(instance) {
		t.Error("the sweep archived a finished instance of an organization that keeps them for ever")
	}
	for name, c := range notifications {
		n, err := notification.New().IDEq(ids[name]).Count(t.Context(), testutils.Executor(h.db))
		if err != nil {
			t.Fatalf("count %q: %v", name, err)
		}
		if kept := n == 1; kept != c.kept {
			t.Errorf("the notification %s was kept=%v, want %v on the organization's 14 days", name, kept, c.kept)
		}
	}

	// Back to the installation's period: the instance goes.
	if _, err := h.repo.OrganizationRetention().Set(h.tenant, entities.OrganizationRetention{
		Organization: &entities.Organization{ID: organization}, Kind: entities.RetentionFinishedInstances,
		EffectiveAt: now.Add(-time.Minute), Reason: "test", SetBy: "boss",
	}); err != nil {
		t.Fatalf("return to the installation's period: %v", err)
	}
	h.sweep()
	if h.left(instance) {
		t.Error("the sweep kept a 60-day-old instance once its organization went back to the installation's 30 days")
	}
}
