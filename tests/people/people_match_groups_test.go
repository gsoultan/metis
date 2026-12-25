package people_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// groupTree nests Payables (a Team) in Finance (a Department) in Finance &
// Admin (a Division), puts dana in Payables as her main group and hana in
// Finance, and makes agus the head of the division. Sales stands apart.
func (w world) groupTree(t *testing.T) (map[string]uuid.UUID, map[string]uuid.UUID) {
	t.Helper()
	people := w.staffDirectory(t)
	groups := map[string]uuid.UUID{}
	for _, name := range []string{"Finance & Admin", "Finance", "Payables", "Sales"} {
		groups[name] = w.newOrgGroup(t, name)
	}
	place := func(group, parent, kind string) {
		body := map[string]any{"kind": kind}
		if parent != "" {
			body["parent_id"] = groups[parent]
		}
		if code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+groups[group].String()), w.userToken, body); code != http.StatusOK {
			t.Fatalf("place %s: %d %s", group, code, raw)
		}
	}
	place("Finance & Admin", "", "Division")
	place("Finance", "Finance & Admin", "Department")
	place("Payables", "Finance", "Team")
	place("Sales", "", "Department")
	for _, m := range []struct{ person, group, role string }{
		{"dana", "Payables", "member"}, {"hana", "Finance", "member"},
		{"agus", "Finance & Admin", "head"}, {"tono", "Sales", "head"},
	} {
		w.joinGroup(t, groups[m.group], people[m.person], m.role)
	}
	return people, groups
}

func (w world) joinGroup(t *testing.T, group, person uuid.UUID, role string) {
	t.Helper()
	if code, raw := w.do(t, http.MethodPut, w.orgGroupsPath("/"+group.String()+"/members/"+person.String()), w.userToken,
		map[string]any{"role": role, "main": true}); code != http.StatusOK {
		t.Fatalf("put %s in %s as %s: %d %s", person, group, role, code, raw)
	}
}

func (w world) tryMatch(t *testing.T, match entities.PeopleMatch, starter string) entities.MatchOutcome {
	t.Helper()
	code, raw := w.do(t, http.MethodPost, "/api/v1/people-match/preview?project_id="+w.project.String(), w.userToken,
		map[string]any{"match": match, "starter": starter})
	var out struct {
		Outcome entities.MatchOutcome `json:"outcome"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("try the match: %d %s", code, raw)
	}
	return out.Outcome
}

func group(op, value string) entities.MatchCondition {
	field := entities.MatchGroup
	if op == entities.MatchHeadOf || op == entities.MatchHeadOfStarters {
		field = entities.MatchGroupRole
	}
	return entities.MatchCondition{Field: field, Op: op, Value: value}
}

// TestRoutingByGroup: a rule names who does a step by the groups they are
// in, by nesting, and by who heads the starter's team, department or
// division, with the head of the group above answering for a group with
// none.
func TestRoutingByGroup(t *testing.T) {
	w := newWorld(t)
	people, groups := w.groupTree(t)
	where := func(conditions ...entities.MatchCondition) entities.PeopleMatch {
		return entities.PeopleMatch{Where: conditions}
	}

	t.Run("in a group is that group alone", func(t *testing.T) {
		if got := w.tryMatch(t, where(group(entities.MatchInGroup, "Finance")), "dana"); strings.Join(got.Usernames, ",") != "hana" {
			t.Errorf("in Finance = %+v, want hana", got)
		}
	})

	t.Run("in, or inside, reaches the groups inside it", func(t *testing.T) {
		got := w.tryMatch(t, entities.PeopleMatch{IncludeStarter: true, Where: []entities.MatchCondition{group(entities.MatchInOrInside, "Finance")}}, "dana")
		if strings.Join(got.Usernames, ",") != "dana,hana" || !strings.Contains(got.Rule, "in Finance, or inside it") {
			t.Errorf("in or inside Finance = %+v, want dana and hana", got)
		}
	})

	t.Run("a group test and a field test both hold", func(t *testing.T) {
		got := w.tryMatch(t, where(group(entities.MatchInOrInside, "Finance & Admin"),
			entities.MatchCondition{Field: "grade", Op: entities.MatchAtLeast, Value: "Supervisor"}), "dana")
		if strings.Join(got.Usernames, ",") != "agus,hana" {
			t.Errorf("Supervisors and above in the division = %+v, want agus, its head, and hana; dana is Staff", got)
		}
	})

	t.Run("head of the starter's division", func(t *testing.T) {
		got := w.tryMatch(t, where(group(entities.MatchHeadOfStarters, "Division")), "dana")
		if strings.Join(got.Usernames, ",") != "agus" || !strings.Contains(got.Rule, "Finance & Admin") {
			t.Errorf("head of dana's division = %+v, want agus", got)
		}
	})

	t.Run("a team with no head is answered by the head above it", func(t *testing.T) {
		got := w.tryMatch(t, where(group(entities.MatchHeadOfStarters, "")), "dana")
		if strings.Join(got.Usernames, ",") != "agus" || !strings.Contains(got.Rule, "answered by the head of Finance & Admin") {
			t.Errorf("head of dana's team = %+v, want agus, from two groups up", got)
		}
	})

	t.Run("a head's own request goes to the head above them", func(t *testing.T) {
		w.joinGroup(t, groups["Finance"], people["hana"], "head")
		if got := w.tryMatch(t, where(group(entities.MatchHeadOf, "Finance")), "dana"); strings.Join(got.Usernames, ",") != "hana" {
			t.Fatalf("head of Finance = %+v, want hana", got)
		}
		if got := w.tryMatch(t, where(group(entities.MatchHeadOf, "Finance")), "hana"); strings.Join(got.Usernames, ",") != "agus" {
			t.Errorf("head of Finance for hana's own request = %+v, want agus", got)
		}
	})

	t.Run("what cannot be found says why", func(t *testing.T) {
		cases := map[string]struct {
			match   entities.PeopleMatch
			starter string
			why     string
		}{
			"no such group":         {where(group(entities.MatchInGroup, "Legal")), "dana", "no group named Legal"},
			"no such kind":          {where(group(entities.MatchHeadOfStarters, "Region")), "dana", "no group of kind Region"},
			"a starter in no group": {where(group(entities.MatchHeadOfStarters, "")), "sari", "the starter is in no group"},
			"nobody in both":        {where(group(entities.MatchInGroup, "Finance"), group(entities.MatchInGroup, "Sales")), "dana", "nobody is in every group"},
		}
		for name, c := range cases {
			got := w.tryMatch(t, c.match, c.starter)
			if len(got.Usernames) != 0 || !strings.Contains(got.Nobody, c.why) {
				t.Errorf("%s: %+v, want nobody because %q", name, got, c.why)
			}
		}
	})

	t.Run("a step is offered to the head of the starter's division", func(t *testing.T) {
		if err := w.deployMatch(t, "by-division", where(group(entities.MatchHeadOfStarters, "Division"))); err != nil {
			t.Fatalf("deploy: %v", err)
		}
		if got := candidates(w.approval(t, "by-division", nil)); got != "agus" {
			t.Errorf("the approval went to %q, want agus", got)
		}
	})

	t.Run("a deploy refuses a group test it cannot read", func(t *testing.T) {
		if err := w.deployMatch(t, "bad-group", where(entities.MatchCondition{Field: entities.MatchGroup, Op: entities.MatchHeadOf, Value: "Finance"})); err == nil {
			t.Error("head of, tested as a group, was deployed")
		}
	})
}

// TestAUnitTestNamesSeveralUnits: "Unit is any of" admits a person in any
// of the units named, and with in_or_inside in the units inside them.
func TestAUnitTestNamesSeveralUnits(t *testing.T) {
	w := newWorld(t)
	w.groupTree(t)
	in := func(op string, units ...string) string {
		c := entities.MatchCondition{Field: entities.MatchGroup, Op: op, Values: units}
		out := w.tryMatch(t, entities.PeopleMatch{Where: []entities.MatchCondition{c}, IncludeStarter: true}, "dana")
		return strings.Join(out.Usernames, ",")
	}
	if got := in(entities.MatchInGroup, "Payables", "Sales"); got != "dana,tono" {
		t.Errorf("in Payables or Sales: %q, want dana,tono", got)
	}
	if got := in(entities.MatchInOrInside, "Finance", "Sales"); got != "dana,hana,tono" {
		t.Errorf("in or inside Finance or Sales: %q, want dana,hana,tono", got)
	}
}
