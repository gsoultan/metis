package people_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

// TestASharedPersonWorksInTheOtherOrganization: once Globex accepts ada from
// Acme, Globex puts her in its own groups, with a role of its own, lets its
// project give her work, and routes to her by those groups. It reads her
// name but never Acme's fields or IDs for her, and cannot change who she
// is: that stays with Acme.
func TestASharedPersonWorksInTheOtherOrganization(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	globex, globexProject, globexAdmin := w.otherOrganization(t, "Globex", "gina")
	globexPath := func(suffix string) string { return "/api/v1/organizations/" + globex.String() + suffix }
	var board uuid.UUID
	if err := w.conn.Main().QueryRow(t.Context(),
		"INSERT INTO workflow_groups (organization_id, name) VALUES ($1, 'Board') RETURNING id", globex).Scan(&board); err != nil {
		t.Fatal(err)
	}
	member := globexPath("/people-groups/" + board.String() + "/members/" + ada.String())
	head := map[string]any{"role": "head", "main": true}

	code, raw := w.do(t, http.MethodPost, "/api/v1/organizations/"+w.org.String()+"/people/"+ada.String()+"/shares", w.userToken,
		map[string]any{"organization_id": globex})
	var shared struct {
		Share entities.PersonShare `json:"share"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &shared) != nil {
		t.Fatalf("share ada: %d %s", code, raw)
	}

	t.Run("not before Globex accepts", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPut, member, globexAdmin, head); code != http.StatusNotFound {
			t.Fatalf("globex put ada in a group before accepting: %d %s, want 404", code, raw)
		}
		code, _, raw := w.setScopeAs(t, globexAdmin, globexProject, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}})
		if code != http.StatusBadRequest {
			t.Fatalf("globex picked ada before accepting: %d %s, want 400", code, raw)
		}
	})

	if code, raw := w.do(t, http.MethodPost, sharesPath(globex, "/"+shared.Share.ID.String()+"/accept"), globexAdmin, nil); code != http.StatusOK {
		t.Fatalf("globex accepts: %d %s", code, raw)
	}

	t.Run("Globex gives her a role of its own", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodPut, member, globexAdmin, head); code != http.StatusOK {
			t.Fatalf("globex makes ada head of its board: %d %s", code, raw)
		}
		code, raw := w.do(t, http.MethodGet, globexPath("/people-groups/"+board.String()+"/members"), globexAdmin, nil)
		if code != http.StatusOK || !strings.Contains(raw, `"username":"ada"`) || !strings.Contains(raw, `"role":"head"`) {
			t.Fatalf("board members: %d %s, want ada as head", code, raw)
		}
		if got := w.peopleOf(t, globex, globexAdmin)["ada"]; len(got.Groups) != 1 || got.Groups[0] != board {
			t.Fatalf("ada in globex = %+v, want her in the board", got)
		}
		// Acme's view of her is untouched: Globex's board is not one of its groups.
		if got := w.peopleOf(t, w.org, w.userToken)["ada"]; len(got.Groups) != 0 {
			t.Fatalf("ada at acme = %+v, want none of globex's groups", got)
		}
	})

	t.Run("Globex's project gives her work", func(t *testing.T) {
		if code, _, raw := w.setScopeAs(t, globexAdmin, globexProject, map[string]any{"mode": "picked", "people": []uuid.UUID{ada}}); code != http.StatusOK {
			t.Fatalf("globex picks ada: %d %s", code, raw)
		}
		people, err := pg.NewWorkflowUserRepository(w.conn).ListByProject(entities.WithSystemContext(t.Context()), globexProject, 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(people) != 1 || people[0].Username != "ada" {
			t.Fatalf("globex's project lists %+v, want ada", people)
		}
		if p := people[0]; p.ExternalID != "" || p.Fields != nil || p.HasCredentials || p.Project.ID != globexProject {
			t.Fatalf("ada in globex's project = %+v, want nothing of acme's", p)
		}
		code, raw := w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+globexProject.String(), globexAdmin,
			map[string]any{"match": rule(group(entities.MatchHeadOf, "Board"))})
		var out struct {
			Outcome entities.MatchOutcome `json:"outcome"`
		}
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || strings.Join(out.Outcome.Usernames, ",") != "ada" {
			t.Fatalf("head of globex's board: %d %s, want ada", code, raw)
		}
		// The longest read a rule makes: a group, and a username besides.
		code, raw = w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+globexProject.String(), globexAdmin,
			map[string]any{"match": rule(group(entities.MatchInGroup, "Board"),
				entities.MatchCondition{Field: entities.MatchUsername, Op: entities.MatchIs, Value: "ada"})})
		if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil || strings.Join(out.Outcome.Usernames, ",") != "ada" {
			t.Fatalf("ada in globex's board: %d %s, want ada", code, raw)
		}
	})

	t.Run("who she is stays with Acme", func(t *testing.T) {
		until := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
		code, raw := w.do(t, http.MethodPut, "/api/v1/participants/"+ada.String()+"/away?project_id="+globexProject.String(), globexAdmin,
			map[string]any{"away": map[string]any{"until": until}})
		if code != http.StatusNotFound {
			t.Fatalf("globex set ada away: %d %s, want 404", code, raw)
		}
	})

	t.Run("ending the share takes her out of Globex's groups and project", func(t *testing.T) {
		if code, raw := w.do(t, http.MethodDelete, sharesPath(globex, "/"+shared.Share.ID.String()), globexAdmin, nil); code != http.StatusOK {
			t.Fatalf("end: %d %s", code, raw)
		}
		if got := w.usernamesIn(t, globexProject); len(got) != 0 {
			t.Fatalf("globex's project still lists %v", got)
		}
		if code, raw := w.do(t, http.MethodPut, member, globexAdmin, head); code != http.StatusNotFound {
			t.Fatalf("globex put ada back after the share ended: %d %s, want 404", code, raw)
		}
	})
}

// TestASharedPersonNeedsAFreeName: a task names who does it by username, so
// an organization that already has an ada cannot accept another one.
func TestASharedPersonNeedsAFreeName(t *testing.T) {
	w := newWorld(t)
	ada := w.personID(t, "ada")
	initech, initechProject, initechAdmin := w.otherOrganization(t, "Initech", "ivan")
	w.exec(t, `INSERT INTO workflow_users (project_id, organization_id, username, active) VALUES ($1, $2, 'ada', true)`, initechProject, initech)
	code, raw := w.do(t, http.MethodPost, "/api/v1/organizations/"+w.org.String()+"/people/"+ada.String()+"/shares", w.userToken,
		map[string]any{"organization_id": initech})
	var shared struct {
		Share entities.PersonShare `json:"share"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &shared) != nil {
		t.Fatalf("share ada: %d %s", code, raw)
	}
	code, raw = w.do(t, http.MethodPost, sharesPath(initech, "/"+shared.Share.ID.String()+"/accept"), initechAdmin, nil)
	if code != http.StatusBadRequest || !strings.Contains(raw, "already has somebody called") {
		t.Fatalf("initech accepted a second ada: %d %s, want 400", code, raw)
	}
	if got := w.shares(t, initech, initechAdmin).Incoming; len(got) != 1 || got[0].Accepted() {
		t.Fatalf("initech's incoming shares = %+v, want ada still waiting", got)
	}
}

func (w world) setScopeAs(t *testing.T, token string, project uuid.UUID, scope any) (int, entities.PeopleScopeImpact, string) {
	t.Helper()
	code, raw := w.do(t, http.MethodPut, "/api/v1/participants/scope?project_id="+project.String(), token, scope)
	var impact entities.PeopleScopeImpact
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &impact); err != nil {
			t.Fatalf("read %s: %v", raw, err)
		}
	}
	return code, impact, raw
}
