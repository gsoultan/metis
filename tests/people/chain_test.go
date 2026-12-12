package people_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func (w world) chain(t *testing.T, person uuid.UUID, which, query string) (int, entities.PeopleChain, string) {
	t.Helper()
	code, raw := w.do(t, http.MethodGet, "/api/v1/participants/"+person.String()+"/"+which+"?project_id="+w.project.String()+query, w.userToken, nil)
	var chain entities.PeopleChain
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &chain); err != nil {
			t.Fatalf("read %s: %v", raw, err)
		}
	}
	return code, chain, raw
}

func usernames(chain entities.PeopleChain) string {
	out := ""
	for i, p := range chain.People {
		if i > 0 {
			out += ","
		}
		out += p.Username
	}
	return out
}

// The people above and below somebody follow reports_to; a chain that comes
// back on itself stops and says so.
func TestManagersAndReports(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	// dana -> agus -> tono; sari -> tono.
	for username, manager := range map[string]string{"agus": "tono", "sari": "tono", "hana": "agus"} {
		if code, body := w.setFields(t, w.userToken, ids[username], map[string]string{"reports_to": manager}); code != http.StatusOK {
			t.Fatalf("%s reports to %s: %d %s", username, manager, code, body)
		}
	}

	if code, chain, raw := w.chain(t, ids["dana"], "managers", ""); code != http.StatusOK || usernames(chain) != "agus,tono" || chain.Ends != "" {
		t.Errorf("dana's managers: %d %s; want agus then tono", code, raw)
	}
	if code, chain, raw := w.chain(t, ids["tono"], "reports", ""); code != http.StatusOK || usernames(chain) != "agus,sari" {
		t.Errorf("tono's direct reports: %d %s; want agus and sari", code, raw)
	}
	code, chain, raw := w.chain(t, ids["tono"], "reports", "&depth=all")
	if code != http.StatusOK || usernames(chain) != "agus,sari,dana,hana" {
		t.Errorf("everyone below tono: %d %s; want agus, sari, then dana, hana", code, raw)
	}
	if len(chain.People) == 4 && chain.People[2].Level != 2 {
		t.Errorf("dana is at level %d below tono; want 2", chain.People[2].Level)
	}
	if code, _, raw := w.chain(t, ids["tono"], "reports", "&field=department"); code != http.StatusBadRequest {
		t.Errorf("a chain by a field that names no person: %d %s, want 400", code, raw)
	}

	if code, body := w.setFields(t, w.userToken, ids["tono"], map[string]string{"reports_to": "dana"}); code != http.StatusOK {
		t.Fatalf("tono reports to dana: %d %s", code, body)
	}
	if code, chain, raw := w.chain(t, ids["dana"], "managers", ""); code != http.StatusOK || usernames(chain) != "agus,tono" || chain.Ends == "" {
		t.Errorf("a chain that loops: %d %s; want agus, tono and why it stops", code, raw)
	}
}

// A rule can offer a step to the starter's manager's manager.
func TestTheManagersManagerApproves(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	if code, body := w.setFields(t, w.userToken, ids["agus"], map[string]string{"reports_to": "tono"}); code != http.StatusOK {
		t.Fatalf("agus reports to tono: %d %s", code, body)
	}
	twoUp := rule(entities.MatchCondition{Field: entities.MatchUsername, Op: entities.MatchSameAsStarter, StarterField: "reports_to", Levels: 2})
	if err := w.deployMatch(t, "two-up", twoUp); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if got := candidates(w.approval(t, "two-up", nil)); got != "tono" {
		t.Errorf("the manager's manager is %q; want tono", got)
	}
	threeUp := rule(entities.MatchCondition{Field: entities.MatchUsername, Op: entities.MatchSameAsStarter, StarterField: "reports_to", Levels: 3})
	threeUp.FallbackGroup = "approvers"
	if err := w.deployMatch(t, "three-up", threeUp); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if task := w.approval(t, "three-up", nil); candidates(task) != "" || groups(task) != "approvers" {
		t.Errorf("a chain that ends early went to %q and %q; want the fallback team", candidates(task), groups(task))
	}
}
