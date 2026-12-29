package userimport_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/contracts"
	"github.com/gsoultan/metis/server/repositories/db"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// TestTheOrganizationSeesHowItLinkedASharedPersonAndCanUnlinkThem: once an
// import confirms a row is somebody shared with the organization, its
// People list says what it recorded for them, who linked them and through
// which import. Unlinking forgets that, so the next import asks again, and
// keeps them on the project and in its groups.
func TestTheOrganizationSeesHowItLinkedASharedPersonAndCanUnlinkThem(t *testing.T) {
	people, project, ada := sharedFixture(t)
	conn := connOf(t)
	if _, err := people.ImportDirectory(system(t), project, entities.DirectoryImport{Kind: "csv",
		CSV:           []byte("external_id,username,email,groups\nG-7,ada,ada.l@ours.test,board\n"),
		Confirmations: []entities.SharedConfirmation{{Username: "ada", PersonID: ada, Same: true}}}); err != nil {
		t.Fatalf("import: %v", err)
	}
	acme := organizationOf(t, project)
	link := personIn(t, conn, acme, ada).Link
	if link == nil || link.ExternalID != "G-7" || link.Email != "ada.l@ours.test" || link.LinkedAt == nil || link.LinkedVia != "import (csv)" {
		t.Fatalf("link %+v, want G-7, ada.l@ours.test, linked by the csv import", link)
	}

	if err := pg.NewPersonShareRepository(conn).Unlink(system(t), acme, ada); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if link := personIn(t, conn, acme, ada).Link; link == nil || *link != (entities.SharedLink{}) {
		t.Fatalf("after unlinking the link is %+v, want nothing recorded", link)
	}
	if !reaches(t, people, project, "ada") {
		t.Fatal("unlinking took ada off the project")
	}
	again := importCSV(t, people, project, "external_id,username,email\nG-7,ada,ada.l@ours.test\n")
	if again.Confirm != 1 || again.Shared != 0 {
		t.Fatalf("summary %+v, want ada asked about again", again)
	}

	if err := pg.NewPersonShareRepository(conn).Unlink(system(t), acme, uuid.New()); !errors.Is(err, apierr.ErrNotFound) {
		t.Fatalf("unlinking somebody not shared: %v, want not found", err)
	}
}

// TestTheHomeOrganizationSeesAPersonsPositionsWhereTheyAreShared: Globex,
// ada's home, sees her place in Acme, which it shares her with: Acme's id and
// email for her and her positions there, without who they report to. Acme
// sees only its own.
func TestTheHomeOrganizationSeesAPersonsPositionsWhereTheyAreShared(t *testing.T) {
	people, project, ada := sharedFixture(t)
	conn := connOf(t)
	if _, err := people.ImportDirectory(system(t), project, entities.DirectoryImport{Kind: "csv",
		CSV:           []byte("external_id,username,email,groups\nG-7,ada,ada.l@ours.test,board\n"),
		Confirmations: []entities.SharedConfirmation{{Username: "ada", PersonID: ada, Same: true}}}); err != nil {
		t.Fatalf("import: %v", err)
	}
	var globex uuid.UUID
	if err := conn.Main().QueryRow(system(t), "SELECT organization_id FROM workflow_users WHERE id = $1", ada).Scan(&globex); err != nil {
		t.Fatal(err)
	}
	home := personIn(t, conn, globex, ada)
	if len(home.Elsewhere) != 1 {
		t.Fatalf("elsewhere %+v, want her place in Acme", home.Elsewhere)
	}
	acme := home.Elsewhere[0]
	if acme.Organization.ID != organizationOf(t, project) || acme.ExternalID != "G-7" || acme.Email != "ada.l@ours.test" ||
		len(acme.Positions) != 1 || acme.Positions[0].GroupName != "board" || acme.Positions[0].ReportsTo != nil {
		t.Fatalf("her place in Acme %+v", acme)
	}
	if home.Link != nil {
		t.Fatalf("her home sees a link %+v; a link is the receiving organization's", home.Link)
	}
	if shared := personIn(t, conn, organizationOf(t, project), ada); len(shared.Elsewhere) != 0 {
		t.Fatalf("Acme sees her elsewhere %+v; only her home does", shared.Elsewhere)
	}
}

func organizationOf(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := connOf(t).Main().QueryRow(system(t), "SELECT organization_id FROM projects WHERE id = $1", project).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// personIn is one person on an organization's People list.
func personIn(t *testing.T, conn *db.Conn, organization, person uuid.UUID) entities.OrganizationPerson {
	t.Helper()
	page, err := pg.NewOrganizationGroupRepository(conn).People(system(t), organization, "", contracts.Pagination{PageSize: 100})
	if err != nil {
		t.Fatalf("people: %v", err)
	}
	for _, p := range page.Items {
		if p.ID == person {
			return p
		}
	}
	t.Fatalf("%s is not on the organization's People list", person)
	return entities.OrganizationPerson{}
}
