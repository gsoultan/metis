package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

func unitSharesPath(org uuid.UUID, suffix string) string {
	return "/api/v1/organizations/" + org.String() + "/unit-shares" + suffix
}

func (w world) unitShares(t *testing.T, org uuid.UUID, token string) entities.UnitShares {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, unitSharesPath(org, ""), token, nil)
	var out entities.UnitShares
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("list unit shares: %d %s", code, raw)
	}
	return out
}

func (w world) joinUnit(t *testing.T, unit, person uuid.UUID) {
	t.Helper()
	if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+unit.String()+"/members/"+person.String()), w.userToken, map[string]any{}); code != http.StatusOK {
		t.Fatalf("put %s in the unit: %d %s", person, code, raw)
	}
}

func (w world) leaveUnit(t *testing.T, unit, person uuid.UUID) {
	t.Helper()
	if code, raw := w.do(t, http.MethodDelete, w.orgGroupsPath("/"+unit.String()+"/members/"+person.String()), w.userToken, nil); code != http.StatusOK {
		t.Fatalf("take %s out of the unit: %d %s", person, code, raw)
	}
}

// outgoingShareOf is acme's share of the person with globex, if any.
func (w world) outgoingShareOf(t *testing.T, username string) (entities.PersonShare, bool) {
	t.Helper()
	for _, s := range w.shares(t, w.org, w.userToken).Outgoing {
		if s.Person.Username == username {
			return s, true
		}
	}
	return entities.PersonShare{}, false
}

// TestAUnitIsSharedWithAnotherOrganization: the home organization shares a
// unit; once the other organization accepts, everybody in it and the units
// inside it is shared. Who joins later is shared, who leaves stops being
// shared, and somebody shared on their own keeps their share. Either side
// ends it, after a preview.
func TestAUnitIsSharedWithAnotherOrganization(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	bob := w.seedPerson(t, "bob", "bob@example.com")
	cara := w.seedPerson(t, "cara", "cara@example.com")
	dave := w.seedPerson(t, "dave", "dave@example.com")
	finance := w.newOrgGroup(t, "Finance")
	payables := w.newOrgGroup(t, "Payables")
	if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+payables.String()), w.userToken, map[string]any{"parent_id": finance}); code != http.StatusOK {
		t.Fatalf("payables into finance: %d %s", code, raw)
	}
	w.joinUnit(t, finance, ada)
	w.joinUnit(t, payables, bob)

	globex, globexProject, globexAdmin := w.otherOrganization(t, "Globex", "gina")
	// Globex already has a bob of its own.
	if _, err := pg.NewWorkflowUserRepository(w.conn).Upsert(entities.WithSystemContext(t.Context()), entities.WorkflowUser{
		Project: &entities.Project{ID: globexProject}, Username: "bob", Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	sharePath := w.orgGroupsPath("/" + finance.String() + "/shares")

	t.Run("only an administrator shares, and only a unit of their own", func(t *testing.T) {
		designer := w.tokenFor(t, "desi", entities.RoleDesigner)
		if code, raw := w.do(t, http.MethodPost, sharePath, designer, map[string]any{"organization_id": globex}); code != http.StatusForbidden {
			t.Fatalf("a designer shared finance: %d %s, want 403", code, raw)
		}
		if code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": w.org}); code != http.StatusBadRequest {
			t.Fatalf("shared with its own organization: %d %s, want 400", code, raw)
		}
		theirs := "/api/v1/organizations/" + globex.String() + "/people-groups/" + finance.String() + "/shares"
		if code, raw := w.do(t, http.MethodPost, theirs, globexAdmin, map[string]any{"organization_id": w.org}); code != http.StatusNotFound {
			t.Fatalf("globex shared acme's unit: %d %s, want 404", code, raw)
		}
	})

	var share entities.UnitShare
	t.Run("a unit share waits for the other organization", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": globex})
		var out struct {
			Share entities.UnitShare `json:"share"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || out.Share.Accepted() || out.Share.Unit.Name != "Finance" || out.Share.People != 2 {
			t.Fatalf("share finance: %d %s, want it pending with its two people", code, raw)
		}
		share = out.Share
		if code, raw := w.do(t, http.MethodPost, sharePath, w.userToken, map[string]any{"organization_id": globex}); code != http.StatusBadRequest {
			t.Fatalf("shared twice: %d %s, want 400", code, raw)
		}
		incoming := w.unitShares(t, globex, globexAdmin).Incoming
		if len(incoming) != 1 || incoming[0].From.ID != w.org || len(incoming[0].NotShared) != 1 || incoming[0].NotShared[0].Person.Username != "bob" {
			t.Fatalf("globex's incoming = %+v, want finance from acme, bob named as not shared", incoming)
		}
		if _, listed := w.peopleOf(t, globex, globexAdmin)["ada"]; listed {
			t.Fatal("ada is in globex's people before globex accepted")
		}
	})

	t.Run("accepting shares everybody in the unit and the units inside it", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPost, unitSharesPath(w.org, "/"+share.ID.String()+"/accept"), w.userToken, nil); code != http.StatusNotFound {
			t.Fatalf("acme accepted its own share: %d %s, want 404", code, raw)
		}
		code, raw := w.do(t, http.MethodPost, unitSharesPath(globex, "/"+share.ID.String()+"/accept"), globexAdmin, nil)
		if code != http.StatusOK {
			t.Fatalf("globex accepts: %d %s", code, raw)
		}
		people := w.peopleOf(t, globex, globexAdmin)
		if got := people["ada"]; got.SharedFrom == nil || got.SharedFrom.ID != w.org {
			t.Fatalf("ada in globex = %+v, want her shared from acme", got)
		}
		if got := people["bob"]; got.SharedFrom != nil {
			t.Fatalf("bob in globex = %+v, want globex's own bob, acme's left out", got)
		}
		personShare, found := w.outgoingShareOf(t, "ada")
		if !found || personShare.Unit == nil || personShare.Unit.Name != "Finance" || !personShare.Accepted() {
			t.Fatalf("ada's share = %+v, want it accepted through finance", personShare)
		}
		code, raw = w.do(t, http.MethodDelete, sharesPath(w.org, "/"+personShare.ID.String()), w.userToken, nil)
		if code != http.StatusBadRequest {
			t.Fatalf("ended ada's share on its own: %d %s, want 400", code, raw)
		}
	})

	t.Run("who joins is shared and who leaves stops being shared", func(t *testing.T) {
		w.joinUnit(t, payables, cara)
		if got := w.peopleOf(t, globex, globexAdmin)["cara"]; got.SharedFrom == nil {
			t.Fatalf("cara in globex = %+v, want her shared on joining payables", got)
		}
		var board uuid.UUID
		if err := w.conn.Main().QueryRow(t.Context(),
			"INSERT INTO workflow_groups (organization_id, name) VALUES ($1, 'Board') RETURNING id", globex).Scan(&board); err != nil {
			t.Fatal(err)
		}
		w.exec(t, "INSERT INTO workflow_group_memberships (workflow_group_id, workflow_user_id) VALUES ($1, $2)", board, cara)
		w.leaveUnit(t, payables, cara)
		if _, listed := w.peopleOf(t, globex, globexAdmin)["cara"]; listed {
			t.Fatal("cara is still in globex's people after leaving payables")
		}
		if got := w.scalar(t, "SELECT count(*)::text FROM workflow_group_memberships WHERE workflow_user_id = $1", cara); got != "0" {
			t.Fatalf("cara is in %s units, want none left of globex's", got)
		}
	})

	t.Run("somebody shared on their own keeps their share when they leave", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPost, "/api/v1/organizations/"+w.org.String()+"/people/"+dave.String()+"/shares", w.userToken, map[string]any{"organization_id": globex})
		if code != http.StatusOK {
			t.Fatalf("share dave: %d %s", code, raw)
		}
		w.joinUnit(t, finance, dave)
		personShare, _ := w.outgoingShareOf(t, "dave")
		if !personShare.Accepted() || personShare.Unit != nil {
			t.Fatalf("dave's share = %+v, want his own share accepted through the unit's", personShare)
		}
		w.leaveUnit(t, finance, dave)
		if _, listed := w.peopleOf(t, globex, globexAdmin)["dave"]; !listed {
			t.Fatal("dave lost his own share on leaving finance")
		}
	})

	t.Run("a unit moved out of the shared unit takes its people with it", func(t *testing.T) {
		w.joinUnit(t, payables, cara)
		if _, listed := w.peopleOf(t, globex, globexAdmin)["cara"]; !listed {
			t.Fatal("cara was not shared on joining payables again")
		}
		if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+payables.String()), w.userToken, map[string]any{"to_top": true}); code != http.StatusOK {
			t.Fatalf("payables to the top: %d %s", code, raw)
		}
		if _, listed := w.peopleOf(t, globex, globexAdmin)["cara"]; listed {
			t.Fatal("cara is still shared after payables left finance")
		}
	})

	t.Run("ending a unit share says what goes, then takes it", func(t *testing.T) {
		code, raw := w.do(t, http.MethodDelete, unitSharesPath(globex, "/"+share.ID.String()+"?dry_run=true"), globexAdmin, nil)
		var preview entities.UnitShareEnding
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &preview) != nil || preview.Applied || preview.People != 1 {
			t.Fatalf("preview: %d %s, want ada alone to go, nothing applied", code, raw)
		}
		code, raw = w.do(t, http.MethodDelete, unitSharesPath(w.org, "/"+share.ID.String()), w.userToken, nil)
		var ended entities.UnitShareEnding
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &ended) != nil || !ended.Applied {
			t.Fatalf("acme ends the unit share: %d %s", code, raw)
		}
		people := w.peopleOf(t, globex, globexAdmin)
		if _, listed := people["ada"]; listed {
			t.Fatal("ada is still in globex's people")
		}
		if _, listed := people["dave"]; !listed {
			t.Fatal("dave's own share went with the unit's")
		}
		w.joinUnit(t, finance, cara)
		if _, listed := w.peopleOf(t, globex, globexAdmin)["cara"]; listed {
			t.Fatal("cara was shared through an ended unit share")
		}
	})

	t.Run("a third organization sees none of it", func(t *testing.T) {
		initech, _, initechAdmin := w.otherOrganization(t, "Initech", "ivan")
		if got := w.unitShares(t, initech, initechAdmin); len(got.Incoming)+len(got.Outgoing) != 0 {
			t.Fatalf("initech sees %+v", got)
		}
		if code, raw := w.do(t, http.MethodGet, unitSharesPath(w.org, ""), initechAdmin, nil); code != http.StatusNotFound && code != http.StatusForbidden {
			t.Fatalf("initech read acme's unit shares: %d %s", code, raw)
		}
	})
}

// TestDeletingASharedUnitEndsItsShare: the people shared through a unit
// stop being shared when the unit goes.
func TestDeletingASharedUnitEndsItsShare(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	finance := w.newOrgGroup(t, "Finance")
	w.joinUnit(t, finance, ada)
	globex, _, globexAdmin := w.otherOrganization(t, "Globex", "gina")
	code, raw := w.do(t, http.MethodPost, w.orgGroupsPath("/"+finance.String()+"/shares"), w.userToken, map[string]any{"organization_id": globex})
	var out struct {
		Share entities.UnitShare `json:"share"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("share finance: %d %s", code, raw)
	}
	if code, raw := w.do(t, http.MethodPost, unitSharesPath(globex, "/"+out.Share.ID.String()+"/accept"), globexAdmin, nil); code != http.StatusOK {
		t.Fatalf("accept: %d %s", code, raw)
	}
	if _, listed := w.peopleOf(t, globex, globexAdmin)["ada"]; !listed {
		t.Fatal("ada was not shared")
	}
	if code, raw := w.do(t, http.MethodDelete, w.orgGroupsPath("/"+finance.String()), w.userToken, nil); code != http.StatusOK {
		t.Fatalf("delete finance: %d %s", code, raw)
	}
	if _, listed := w.peopleOf(t, globex, globexAdmin)["ada"]; listed {
		t.Fatal("ada is still shared after finance was deleted")
	}
	if got := w.unitShares(t, globex, globexAdmin); len(got.Incoming) != 0 {
		t.Fatalf("globex still sees %+v", got.Incoming)
	}
}
