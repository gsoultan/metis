package app

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/models"
	"github.com/gsoultan/metis/server/repositories/store/notification"
	"github.com/gsoultan/metis/tests/testutils"
)

// The notifications about no instance grew for as long as the server ran: the
// finished-instance archive takes those about an instance with it, and nothing
// took the rest. The sweep removes them on their periods, read or cleared ones
// sooner, and never one about an instance that is still live.
func TestTheRetentionPassForgetsOldNotificationsAndKeepsThoseOfALiveInstance(t *testing.T) {
	h := newHeldSweep(t)
	// The installation's defaults: 90 days for read, 365 for unread.
	t.Setenv(envRetainReadNotificationsDays, "")
	t.Setenv(envRetainUnreadNotificationsDays, "")
	keep := resolveOptInRetention()

	running := uuid.Must(uuid.NewV7())
	if _, err := h.repo.Process().Create(h.tenant, models.ProcessInstanceModel{
		Base: models.Base{ID: models.FromUUID(running)}, ProjectID: models.FromUUID(h.project),
		DefinitionID: models.FromUUID(h.definition), Status: models.ProcessActive,
	}); err != nil {
		t.Fatalf("seed the running instance: %v", err)
	}

	now := time.Now()
	type seeded struct {
		read, cleared bool
		age           time.Duration
		instance      uuid.UUID
		kept          bool
	}
	cases := map[string]seeded{
		"read, 100 days old":                     {read: true, age: 100 * day},
		"read, 30 days old":                      {read: true, age: 30 * day, kept: true},
		"cleared unread, 100 days old":           {cleared: true, age: 100 * day},
		"unread, 100 days old":                   {age: 100 * day, kept: true},
		"unread, 400 days old":                   {age: 400 * day},
		"read, 400 days old, of a live instance": {read: true, age: 400 * day, instance: running, kept: true},
	}
	ids := make(map[string]uuid.UUID, len(cases))
	ex := testutils.Executor(h.db)
	for name, c := range cases {
		row := notification.Create()
		id := uuid.Must(uuid.NewV7())
		row.SetID(id)
		row.SetUserID("ada")
		row.SetType("task_assignment")
		row.SetTitle(name)
		row.SetMessage(name)
		row.SetIsRead(c.read)
		row.SetCreatedAt(now.Add(-c.age))
		row.SetUpdatedAt(now.Add(-c.age))
		if c.cleared {
			row.SetDeletedAt(now.Add(-c.age))
		}
		if c.instance != uuid.Nil {
			row.SetInstanceID(c.instance)
			row.SetProjectID(h.project)
		}
		if _, err := row.Insert(t.Context(), ex); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
		ids[name] = id
	}

	h.app.sweepRetention(entities.WithSystemContext(t.Context()), now, keep)

	for name, c := range cases {
		var n int
		if err := h.db.Main().QueryRow(t.Context(), `SELECT count(*) FROM "notifications" WHERE "id" = $1`, ids[name]).Scan(&n); err != nil {
			t.Fatalf("count %q: %v", name, err)
		}
		switch {
		case c.kept && n != 1:
			t.Errorf("the sweep removed the notification %s", name)
		case !c.kept && n != 0:
			t.Errorf("the sweep kept the notification %s", name)
		}
	}
	var status string
	if err := h.db.Main().QueryRow(t.Context(), `SELECT "status" FROM "process_instances" WHERE "id" = $1`, running).Scan(&status); err != nil {
		t.Fatalf("read the running instance: %v", err)
	}
	if status != string(models.ProcessActive) {
		t.Errorf("the running instance is %q after the sweep, want it untouched", status)
	}
}

// Notifications can be swept only from the system context: the sweep spans
// every tenant, and a request must never reach it.
func TestForgettingNotificationsIsRefusedOutsideTheSystemContext(t *testing.T) {
	h := newHeldSweep(t)
	if _, err := h.repo.Notification().ForgetUnlinkedBefore(h.tenant, time.Now(), time.Now(), entities.RetentionScope{}); err == nil {
		t.Fatal("a tenant's context swept every tenant's notifications")
	}
}
