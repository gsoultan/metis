package userimport_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// An HR export lists somebody once per position. Rows with one external ID
// are one person: the first row's position is the main one, the others are
// more positions, and their teams and roles are joined.
func TestRowsOfOnePersonAreTheirPositions(t *testing.T) {
	result, err := userimport.FromJSONWith([]byte(`[
	  {"id":"G-1","username":"budi","unit":"Finance","title":"Finance Director","roles":"Approver","groups":"board"},
	  {"id":"G-2","username":"rina","unit":"Payables"},
	  {"id":"G-1","username":"BUDI","unit":"Audit Committee","title":"Member","roles":"Buyer;approver","groups":"audit"}
	]`), userimport.Mapping{"external_id": "id", "unit": "unit", "title": "title", "roles": "roles"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 2 || len(result.Problems) != 0 {
		t.Fatalf("want budi and rina: %+v %v", result.Rows, result.Problems)
	}
	budi := result.Rows[0]
	if budi.Username != "budi" || !slices.Equal(budi.Lines, []int{1, 3}) || budi.Place.Unit != "Finance" || budi.Place.Title != "Finance Director" {
		t.Fatalf("budi's main position should be his first row's: %+v", budi)
	}
	if len(budi.Place.Also) != 1 || budi.Place.Also[0] != (userimport.Position{Unit: "Audit Committee", Title: "Member"}) {
		t.Fatalf("budi's second row should be another position: %+v", budi.Place.Also)
	}
	if !slices.Equal(budi.Place.Roles, []string{"Approver", "Buyer"}) || !slices.Equal(budi.Groups, []string{"board", "audit"}) {
		t.Fatalf("budi's roles and teams should be joined: %v %v", budi.Place.Roles, budi.Groups)
	}
}

// One person holds one position in a unit, so two rows putting them in one
// unit say two different things about it, and neither is written.
func TestTwoRowsInOneUnitAreRefused(t *testing.T) {
	result, err := userimport.FromJSONWith([]byte(`[
	  {"username":"budi","unit":"Finance","title":"Director"},
	  {"username":"budi","unit":"finance","title":"Analyst"}
	]`), userimport.Mapping{"unit": "unit", "title": "title"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 0 || len(result.Problems) != 2 || !strings.Contains(result.Problems[0].Reason, "lines 1 and 2 both put them in finance") {
		t.Fatalf("want both rows refused: %+v %v", result.Rows, result.Problems)
	}
}

// A check shows one person per ID, with every line that named them and
// each position, the main one first.
func TestACheckShowsAPersonWithTheirPositions(t *testing.T) {
	ctx, svc, projectID := fixture(t)
	check, err := svc.CheckDirectoryImport(ctx, projectID, entities.DirectoryImport{Kind: "csv",
		CSV:     []byte("external_id,username,unit,title\nG-1,budi,Finance,Director\nG-2,rina,Payables,\nG-1,budi,Audit,Member\n"),
		Mapping: map[string]string{"unit": "unit", "title": "title"}})
	if err != nil {
		t.Fatal(err)
	}
	if check.Counts["new"] != 2 {
		t.Fatalf("want two people, got %v", check.Counts)
	}
	budi := check.Rows[0]
	want := []entities.CheckedPosition{{Unit: "Finance", Title: "Director", Main: true}, {Unit: "Audit", Title: "Member"}}
	if budi.Username != "budi" || !slices.Equal(budi.Lines, []int{2, 4}) || !slices.Equal(budi.Positions, want) {
		t.Fatalf("budi should be one row with both positions: %+v", budi)
	}
}

// A sync puts somebody in every position their directory lists, the first
// as main. When the directory lists fewer, the ones it dropped end and the
// one left becomes main.
func TestASyncPlacesEveryPositionTheDirectoryLists(t *testing.T) {
	t.Setenv("METIS_HTTP_ALLOW_PRIVATE_NETWORKS", "true")
	sync, people, projectID := placeFixture(t)
	id := savePlacingSource(t, sync, projectID, feeds(t,
		`[{"login":"hana","dept":"Finance"},
		  {"login":"dimas","dept":"Finance","job":"CFO","roles":["Approver"]},
		  {"login":"dimas","dept":"Payables","job":"Acting Head of Payables","manager":"hana","roles":["Buyer"]}]`,
		`[{"login":"hana","dept":"Finance"},
		  {"login":"dimas","dept":"Payables","job":"Payables Lead","manager":"hana"}]`))

	first, err := sync.SyncSource(system(t), id)
	if err != nil || first.Created != 2 || len(first.Problems) != 0 {
		t.Fatalf("first sync: %+v, %v", first, err)
	}
	dimas := personNamed(t, people, projectID, "dimas")
	main, ok := entities.MainPosition(dimas.Positions)
	if len(dimas.Positions) != 2 || !ok || main.GroupName != "Finance" || main.Title != "CFO" {
		t.Fatalf("dimas should be CFO in Finance, his main position, and hold one more: %+v", dimas.Positions)
	}
	var payables *entities.PersonPosition
	for i := range dimas.Positions {
		if dimas.Positions[i].GroupName == "Payables" {
			payables = &dimas.Positions[i]
		}
	}
	if payables == nil || payables.Main || payables.Title != "Acting Head of Payables" || payables.ReportsTo == nil || payables.ReportsTo.Username != "hana" || !payables.FromDirectory {
		t.Fatalf("dimas's Payables position should be his second row's: %+v", payables)
	}
	if !slices.Equal(dimas.Roles, []string{"Approver", "Buyer"}) {
		t.Fatalf("dimas's roles should be both rows': %v", dimas.Roles)
	}

	second, err := sync.SyncSource(system(t), id)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	dimas = personNamed(t, people, projectID, "dimas")
	if len(dimas.Positions) != 1 || dimas.Positions[0].GroupName != "Payables" || !dimas.Positions[0].Main || dimas.Positions[0].Title != "Payables Lead" {
		t.Fatalf("dimas should now hold only Payables, as main: %+v", dimas.Positions)
	}
	if second.Moved != 1 || !hasChange(second.Changes, "dimas", "moved from Finance to Payables") {
		t.Fatalf("the summary should say dimas moved: %+v", second)
	}
}
