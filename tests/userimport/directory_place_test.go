package userimport_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/services/contracts"
	"github.com/gsoultan/metis/server/domains/services/impl"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// placeFixture is a project whose organization has the units Finance and
// Payables and the role Approver, and a sync service that places people.
func placeFixture(t *testing.T) (contracts.ParticipantSyncService, contracts.WorkflowUserService, uuid.UUID) {
	sync, people, projectID, _ := placeFixtureWithOrganization(t)
	return sync, people, projectID
}

func placeFixtureWithOrganization(t *testing.T) (contracts.ParticipantSyncService, contracts.WorkflowUserService, uuid.UUID, uuid.UUID) {
	t.Helper()
	_, _, projectID := fixture(t)
	conn := connOf(t)
	var organizationID uuid.UUID
	if err := conn.Main().QueryRow(system(t), "SELECT organization_id FROM projects WHERE id = $1", projectID).Scan(&organizationID); err != nil {
		t.Fatalf("read the organization: %v", err)
	}
	groups := pg.NewOrganizationGroupRepository(conn)
	for _, name := range []string{"Finance", "Payables"} {
		if _, err := groups.Create(system(t), organizationID, entities.NewGroup{Name: name}); err != nil {
			t.Fatalf("make %s: %v", name, err)
		}
	}
	roles := pg.NewWorkflowRoleRepository(conn)
	for _, name := range []string{"Approver", "Buyer"} {
		if _, err := roles.CreateRole(system(t), organizationID, name, ""); err != nil {
			t.Fatalf("make %s: %v", name, err)
		}
	}
	directory := pg.NewWorkflowUserRepository(conn)
	people := impl.NewWorkflowUserService(directory,
		impl.WithWorkflowRoles(roles),
		impl.WithDirectoryPlacement(pg.NewDirectoryPlacementRepository(conn)))
	sync := impl.NewParticipantSyncService(pg.NewParticipantSourceRepository(conn), impl.WorkflowUserServiceFor(people), directory, impl.NewNoOpLocker())
	return sync, people, projectID, organizationID
}

// feeds serves one document per call, the last one again once they run out.
func feeds(t *testing.T, documents ...string) string {
	t.Helper()
	var call atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(call.Add(1)) - 1
		_, _ = w.Write([]byte(documents[min(n, len(documents)-1)]))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func savePlacingSource(t *testing.T, sync contracts.ParticipantSyncService, projectID uuid.UUID, url string) uuid.UUID {
	t.Helper()
	id, err := sync.SaveSource(system(t), entities.ParticipantSource{
		Project: &entities.Project{ID: projectID},
		Name:    "HR",
		Kind:    "http",
		Config: map[string]any{"url": url, "mapping": map[string]any{
			"username": "login", "unit": "dept", "title": "job", "reports_to": "manager", "roles": "roles",
		}},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("save source: %v", err)
	}
	return id
}

func personNamed(t *testing.T, people contracts.WorkflowUserService, projectID uuid.UUID, username string) entities.WorkflowUser {
	t.Helper()
	listed, err := people.ListWorkflowUsers(system(t), projectID, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, person := range listed {
		if person.Username == username {
			return person
		}
	}
	t.Fatalf("%s is not in People", username)
	return entities.WorkflowUser{}
}

// A directory that maps a unit, title, manager and roles puts each person in
// a position, and records which source wrote them.
func TestASyncPutsPeopleWhereTheirDirectorySays(t *testing.T) {
	t.Setenv("METIS_HTTP_ALLOW_PRIVATE_NETWORKS", "true")
	sync, people, projectID := placeFixture(t)
	id := savePlacingSource(t, sync, projectID, feeds(t,
		`[{"login":"hana","dept":"Finance","job":"Finance Manager","roles":["Approver"]},
		  {"login":"dewi","dept":"Payables","job":"Accountant","manager":"hana","roles":["approver","Buyer"]},
		  {"login":"bima","dept":"Legal","job":"Counsel","manager":"old.boss"}]`))

	summary, err := sync.SyncSource(system(t), id)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if summary.Created != 3 || len(summary.Problems) != 0 {
		t.Fatalf("three people should arrive, got %+v", summary)
	}

	dewi := personNamed(t, people, projectID, "dewi")
	main, ok := entities.MainPosition(dewi.Positions)
	if !ok || main.GroupName != "Payables" || main.Title != "Accountant" || !main.FromDirectory {
		t.Fatalf("dewi should be an Accountant in Payables, from the directory: %+v", dewi.Positions)
	}
	if main.ReportsTo == nil || main.ReportsTo.Username != "hana" {
		t.Fatalf("dewi should report to hana, a manager the same sync brought in: %+v", main.ReportsTo)
	}
	if !slices.Equal(dewi.Roles, []string{"Approver", "Buyer"}) || !slices.Equal(dewi.DirectoryRoles, dewi.Roles) {
		t.Fatalf("dewi's roles, by any case, should be the directory's: %v / %v", dewi.Roles, dewi.DirectoryRoles)
	}
	if dewi.SyncedFrom == nil || *dewi.SyncedFrom != id || dewi.SyncedAt == nil {
		t.Fatalf("dewi should say which source wrote her and when: %v %v", dewi.SyncedFrom, dewi.SyncedAt)
	}

	// A unit the organization does not have places nobody and says so.
	bima := personNamed(t, people, projectID, "bima")
	if len(bima.Positions) != 0 {
		t.Fatalf("Legal is not a unit, so bima should hold no position: %+v", bima.Positions)
	}
	if !hasNote(summary.Notes, "bima", "Legal is not a unit") {
		t.Fatalf("the summary should say Legal is not a unit: %+v", summary.Notes)
	}
}

// A second sync moves a person the directory moved, keeps a role given by
// hand, and takes away a role the directory no longer names.
func TestASyncMovesPeopleAndKeepsWhatWasGivenByHand(t *testing.T) {
	t.Setenv("METIS_HTTP_ALLOW_PRIVATE_NETWORKS", "true")
	sync, people, projectID, organizationID := placeFixtureWithOrganization(t)
	id := savePlacingSource(t, sync, projectID, feeds(t,
		`[{"login":"hana","dept":"Finance"},{"login":"dewi","dept":"Payables","job":"Accountant","roles":["Approver"]}]`,
		`[{"login":"hana","dept":"Finance"},{"login":"dewi","dept":"Finance","job":"Senior Accountant","manager":"hana","roles":[]}]`))

	if _, err := sync.SyncSource(system(t), id); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	dewi := personNamed(t, people, projectID, "dewi")
	if _, err := pg.NewWorkflowRoleRepository(connOf(t)).SetPersonRoles(system(t), organizationID, dewi.ID, []string{"Approver", "Buyer"}); err != nil {
		t.Fatalf("give dewi Buyer by hand: %v", err)
	}

	summary, err := sync.SyncSource(system(t), id)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if summary.Moved != 1 {
		t.Fatalf("dewi moved unit, got %+v", summary)
	}
	dewi = personNamed(t, people, projectID, "dewi")
	if len(dewi.Positions) != 1 || dewi.Positions[0].GroupName != "Finance" || dewi.Positions[0].Title != "Senior Accountant" {
		t.Fatalf("dewi should now hold only her Finance position: %+v", dewi.Positions)
	}
	if !slices.Equal(dewi.Roles, []string{"Buyer"}) {
		t.Fatalf("the directory took Approver away and Buyer was given by hand: %v", dewi.Roles)
	}
	if !hasChange(summary.Changes, "dewi", "moved from Payables to Finance") {
		t.Fatalf("the summary should say dewi moved: %+v", summary.Changes)
	}
}

// Syncing one person writes only them, and somebody the source does not
// name is not found.
func TestSyncingOnePerson(t *testing.T) {
	t.Setenv("METIS_HTTP_ALLOW_PRIVATE_NETWORKS", "true")
	sync, people, projectID := placeFixture(t)
	id := savePlacingSource(t, sync, projectID, feeds(t,
		`[{"login":"hana","dept":"Finance","job":"Manager"},{"login":"dewi","dept":"Payables","job":"Accountant"}]`,
		`[{"login":"hana","dept":"Finance","job":"Director"},{"login":"dewi","dept":"Payables","job":"Head of Payables"}]`))

	if _, err := sync.SyncSource(system(t), id); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	summary, err := sync.SyncPerson(system(t), id, "dewi")
	if err != nil {
		t.Fatalf("sync dewi: %v", err)
	}
	if !hasChange(summary.Changes, "dewi", "title Accountant → Head of Payables") {
		t.Fatalf("the summary should say dewi's title changed: %+v", summary.Changes)
	}
	if got := personNamed(t, people, projectID, "dewi").Positions[0].Title; got != "Head of Payables" {
		t.Fatalf("dewi's title should be read again, got %q", got)
	}
	if got := personNamed(t, people, projectID, "hana").Positions[0].Title; got != "Manager" {
		t.Fatalf("hana was not asked for and should be as she was, got %q", got)
	}

	if _, err := sync.SyncPerson(system(t), id, "zed"); !errors.Is(err, apierr.ErrNotFound) {
		t.Fatalf("a person the source does not name should not be found, got %v", err)
	}
}

func hasNote(notes []entities.ImportProblem, username, says string) bool {
	return slices.ContainsFunc(notes, func(n entities.ImportProblem) bool {
		return n.Username == username && strings.Contains(n.Reason, says)
	})
}

func hasChange(changes []entities.ImportChange, username, says string) bool {
	return slices.ContainsFunc(changes, func(c entities.ImportChange) bool {
		return c.Username == username && strings.Contains(c.Change, says)
	})
}
