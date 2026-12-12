package people_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// The leave-request example in docs/examples deploys as written, and its HR
// step routes the requests docs/people-routing.md says it does.
func TestTheLeaveRequestExample(t *testing.T) {
	w := newWorld(t)
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))

	var directory struct {
		Fields []map[string]any `json:"fields"`
		People []struct {
			Username string            `json:"username"`
			Teams    []string          `json:"teams"`
			Fields   map[string]string `json:"fields"`
		} `json:"people"`
	}
	readExample(t, "leave-request.people.json", &directory)
	for _, field := range directory.Fields {
		key, _ := field["key"].(string)
		if code, body := w.defineField(t, key, field); code != http.StatusOK {
			t.Fatalf("define %s: %d %s", key, code, body)
		}
	}
	hr := []uuid.UUID{}
	for _, p := range directory.People {
		id := w.seedPerson(t, p.Username, p.Username+"@example.com")
		if code, body := w.setFields(t, w.userToken, id, p.Fields); code != http.StatusOK {
			t.Fatalf("set %s's fields: %d %s", p.Username, code, body)
		}
		if len(p.Teams) > 0 {
			hr = append(hr, id)
		}
	}
	w.seedGroup(t, "HR", hr...)

	var decision entities.DecisionDefinition
	readExample(t, "leave-request.decision.json", &decision)
	decision.Project = &entities.Project{ID: w.project}
	if _, err := w.svc.CreateDecision(ctx, decision); err != nil {
		t.Fatalf("deploy the decision table: %v", err)
	}
	var def entities.ProcessDefinition
	readExample(t, "leave-request.definition.json", &def)
	def.Project = &entities.Project{ID: w.project}
	if _, err := w.svc.CreateDefinition(ctx, &def); err != nil {
		t.Fatalf("deploy the process: %v", err)
	}

	matchOf := func(nodeID string) entities.PeopleMatch {
		for _, n := range def.Nodes {
			if n.ID == nodeID {
				match, _, err := entities.PeopleMatchOf(*n)
				if err != nil {
					t.Fatal(err)
				}
				return match
			}
		}
		t.Fatalf("no step %s", nodeID)
		return entities.PeopleMatch{}
	}
	try := func(match entities.PeopleMatch, starter string, vars map[string]any) entities.MatchOutcome {
		code, raw := w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+w.project.String(), w.userToken,
			map[string]any{"match": match, "starter": starter, "variables": vars})
		if code != http.StatusOK {
			t.Fatalf("try for %s: %d %s", starter, code, raw)
		}
		var out struct {
			Outcome entities.MatchOutcome `json:"outcome"`
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out.Outcome
	}

	if got := try(matchOf("manager-approves"), "fajar", nil); strings.Join(got.Usernames, ",") != "tono" {
		t.Errorf("fajar's manager step goes to %v; want tono", got.Usernames)
	}
	hrStep := matchOf("hr-approves")
	cases := []struct {
		starter, leave string
		days           int
		hrLocation     string
		want           string
		rule           int
	}{
		{"fajar", "Annual", 3, "Branch 2", "sari", 2},
		{"fajar", "Annual", 14, "Branch 2", "budi,rina", 1},
		{"fajar", "Maternity", 5, "HO", "budi,rina", 2},
		{"lusi", "Annual", 2, "Branch 1", "eka", 2},
		{"wati", "Annual", 2, "HO", "budi,rina", 2},
	}
	for _, c := range cases {
		got := try(hrStep, c.starter, map[string]any{"leaveType": c.leave, "days": c.days, "hrLocation": c.hrLocation})
		if strings.Join(got.Usernames, ",") != c.want || got.RuleNumber != c.rule {
			t.Errorf("%s, %s for %d days: %v by rule %d; want %s by rule %d", c.starter, c.leave, c.days, got.Usernames, got.RuleNumber, c.want, c.rule)
		}
	}
}

func readExample(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("../../docs/examples"), name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
}
