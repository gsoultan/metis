package peoplematch

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func TestValidateGroupTests(t *testing.T) {
	where := func(c entities.MatchCondition) entities.PeopleMatch {
		return entities.PeopleMatch{Where: []entities.MatchCondition{c}}
	}
	accepted := map[string]entities.MatchCondition{
		"in a group":               {Field: entities.MatchGroup, Op: entities.MatchInGroup, Value: "Finance"},
		"in or inside a group":     {Field: entities.MatchGroup, Op: entities.MatchInOrInside, Value: "Finance"},
		"head of a group":          {Field: entities.MatchGroupRole, Op: entities.MatchHeadOf, Value: "Finance"},
		"head of the starter's":    {Field: entities.MatchGroupRole, Op: entities.MatchHeadOfStarters},
		"head of starter's a kind": {Field: entities.MatchGroupRole, Op: entities.MatchHeadOfStarters, Value: "Division"},
	}
	for name, c := range accepted {
		if err := Validate(where(c), ruleFields); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	refused := map[string]entities.MatchCondition{
		"in no group":           {Field: entities.MatchGroup, Op: entities.MatchInGroup},
		"head of no group":      {Field: entities.MatchGroupRole, Op: entities.MatchHeadOf, Value: " "},
		"in, as a group role":   {Field: entities.MatchGroupRole, Op: entities.MatchInGroup, Value: "Finance"},
		"head of, as a group":   {Field: entities.MatchGroup, Op: entities.MatchHeadOf, Value: "Finance"},
		"in with levels":        {Field: entities.MatchGroup, Op: entities.MatchInGroup, Value: "Finance", Levels: 2},
		"in with a variable":    {Field: entities.MatchGroup, Op: entities.MatchInOrInside, Value: "Finance", Variable: "dept"},
		"a group with a return": {Field: entities.MatchGroup, Op: entities.MatchInGroup, Value: "Fin\nance"},
	}
	for name, c := range refused {
		if err := Validate(where(c), ruleFields); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	match := entities.PeopleMatch{Where: []entities.MatchCondition{
		{Field: entities.MatchGroup, Op: entities.MatchInGroup, Value: "Finance"},
		{Field: "grade", Op: entities.MatchIs, Value: "Manager"},
	}}
	if used := FieldsUsed(match); !slices.Equal(used, []string{"grade"}) {
		t.Errorf("fields used = %v, want only grade: a group is not a field", used)
	}
}

func TestGroupTreeWalks(t *testing.T) {
	ids := map[string]uuid.UUID{}
	for _, name := range []string{"Admin", "Finance", "Payables", "Receivables", "Sales", "Elsewhere"} {
		ids[name] = uuid.New()
	}
	in := func(name string) *uuid.UUID { id := ids[name]; return &id }
	tree := NewGroupTree([]entities.GroupNode{
		{ID: ids["Admin"], Name: "Finance & Admin", Kind: "Division", Nameable: true},
		{ID: ids["Finance"], Name: "Finance", Kind: "Department", ParentID: in("Admin"), Nameable: true},
		{ID: ids["Payables"], Name: "Payables", Kind: "Team", ParentID: in("Finance"), Nameable: true},
		{ID: ids["Receivables"], Name: "Receivables", Kind: "Team", ParentID: in("Finance"), Nameable: true},
		{ID: ids["Sales"], Name: "Sales", Kind: "Department", Nameable: true},
		{ID: ids["Elsewhere"], Name: "Elsewhere", ParentID: in("Payables")},
	})

	if g, ok := tree.Named("Finance"); !ok || g.ID != ids["Finance"] {
		t.Errorf("Finance by name = %+v %v", g, ok)
	}
	if g, ok := tree.Named(ids["Sales"].String()); !ok || g.Name != "Sales" {
		t.Errorf("Sales by id = %+v %v", g, ok)
	}
	if _, ok := tree.Named("Elsewhere"); ok {
		t.Error("a group another project made was named")
	}

	inside := tree.Inside(ids["Finance"])
	for _, name := range []string{"Finance", "Payables", "Receivables", "Elsewhere"} {
		if !slices.Contains(inside, ids[name]) {
			t.Errorf("%s is not inside Finance", name)
		}
	}
	if slices.Contains(inside, ids["Admin"]) || slices.Contains(inside, ids["Sales"]) {
		t.Errorf("inside Finance reaches out of it: %v", inside)
	}

	if g, ok := tree.OfKind(ids["Payables"], "division"); !ok || g.ID != ids["Admin"] {
		t.Errorf("Payables' division = %+v %v, want Finance & Admin", g, ok)
	}
	if g, ok := tree.OfKind(ids["Payables"], ""); !ok || g.ID != ids["Payables"] {
		t.Errorf("Payables' own group = %+v %v", g, ok)
	}
	if _, ok := tree.OfKind(ids["Sales"], "Division"); ok {
		t.Error("Sales found a division above it")
	}
}

// A tree whose data loops is walked to an end, not forever.
func TestGroupTreeSurvivesALoop(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	tree := NewGroupTree([]entities.GroupNode{{ID: a, Name: "A", ParentID: &b}, {ID: b, Name: "B", ParentID: &a}})
	if up := tree.Up(a); len(up) != 2 {
		t.Errorf("up from A = %d groups, want 2", len(up))
	}
	if inside := tree.Inside(a); len(inside) != 2 {
		t.Errorf("inside A = %d groups, want 2", len(inside))
	}
	if _, ok := tree.OfKind(a, "Division"); ok {
		t.Error("a kind no group has was found")
	}
}

func TestMainGroup(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if _, why := MainGroup(nil); why == "" {
		t.Error("somebody in no group has a main group")
	}
	if got, why := MainGroup([]entities.GroupMembership{{GroupID: a}}); why != "" || got != a {
		t.Errorf("one group = %v %q", got, why)
	}
	if _, why := MainGroup([]entities.GroupMembership{{GroupID: a}, {GroupID: b}}); why == "" {
		t.Error("two groups, none main, answered one")
	}
	if got, _ := MainGroup([]entities.GroupMembership{{GroupID: a}, {GroupID: b, Main: true}}); got != b {
		t.Errorf("main = %v, want the one marked", got)
	}
}
