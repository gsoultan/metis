package grouptree

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// acme is the organization in the mockups:
//
//	Finance & Admin (Division) > Finance (Department) > Accounts payable, Payroll (Team)
//	Operations (Division) > Warehouse (Department) > Night shift (Team)
//	Budget committee (Team) at the top
type acme struct {
	tree                                           *Tree
	financeAdmin, finance, payable, payroll        uuid.UUID
	operations, warehouse, nightShift, budget      uuid.UUID
	dewi, rina, agus, budi, hana, tono, joko, sari uuid.UUID
	members                                        []Member
}

func newAcme() acme {
	a := acme{}
	ids := []*uuid.UUID{&a.financeAdmin, &a.finance, &a.payable, &a.payroll, &a.operations, &a.warehouse, &a.nightShift, &a.budget,
		&a.dewi, &a.rina, &a.agus, &a.budi, &a.hana, &a.tono, &a.joko, &a.sari}
	for _, id := range ids {
		*id = uuid.New()
	}
	a.tree = New([]Group{
		{ID: a.financeAdmin, Name: "Finance & Admin", Kind: "Division"},
		{ID: a.finance, Parent: a.financeAdmin, Name: "Finance", Kind: "Department"},
		{ID: a.payable, Parent: a.finance, Name: "Accounts payable", Kind: "Team"},
		{ID: a.payroll, Parent: a.finance, Name: "Payroll", Kind: "Team"},
		{ID: a.operations, Name: "Operations", Kind: "Division"},
		{ID: a.warehouse, Parent: a.operations, Name: "Warehouse", Kind: "Department"},
		{ID: a.nightShift, Parent: a.warehouse, Name: "Night shift", Kind: "Team"},
		{ID: a.budget, Name: "Budget committee", Kind: "Team"},
	})
	a.members = []Member{
		{Person: a.dewi, Group: a.financeAdmin, Role: RoleHead},
		{Person: a.rina, Group: a.finance, Role: RoleHead, Main: true},
		{Person: a.rina, Group: a.budget, Role: RoleMember},
		{Person: a.agus, Group: a.payable, Role: RoleHead, Main: true},
		{Person: a.agus, Group: a.payroll, Role: RoleMember},
		{Person: a.budi, Group: a.payable, Role: RoleMember},
		{Person: a.hana, Group: a.payroll, Role: RoleHead},
		{Person: a.tono, Group: a.operations, Role: RoleHead},
		{Person: a.joko, Group: a.warehouse, Role: RoleHead},
		{Person: a.sari, Group: a.nightShift, Role: RoleMember},
	}
	return a
}

func (a acme) membershipsOf(person uuid.UUID) []Member {
	var out []Member
	for _, m := range a.members {
		if m.Person == person {
			out = append(out, m)
		}
	}
	return out
}

func TestTheRootsAndChildrenAreByName(t *testing.T) {
	a := newAcme()
	if got, want := a.tree.Roots(), []uuid.UUID{a.budget, a.financeAdmin, a.operations}; !slices.Equal(got, want) {
		t.Errorf("roots %v; want Budget committee, Finance & Admin, Operations", got)
	}
	if got, want := a.tree.Children(a.finance), []uuid.UUID{a.payable, a.payroll}; !slices.Equal(got, want) {
		t.Errorf("Finance's children %v; want Accounts payable, Payroll", got)
	}
}

func TestTheStartersDivisionIsFoundFromTheirMainTeam(t *testing.T) {
	a := newAcme()
	tests := []struct {
		name   string
		person uuid.UUID
		kind   string
		want   uuid.UUID
		found  bool
	}{
		{"Budi's only team answers for them", a.budi, "division", a.financeAdmin, true},
		{"Agus is in two teams and marked Accounts payable main", a.agus, "Department", a.finance, true},
		{"the group itself counts when it is the kind asked for", a.sari, "team", a.nightShift, true},
		{"Rina's main group is a department, so her team is not asked", a.rina, "team", uuid.Nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			main, ok := MainGroup(a.membershipsOf(tt.person))
			if !ok {
				t.Fatal("no main group")
			}
			got, found := a.tree.OfKind(main, tt.kind)
			if got != tt.want || found != tt.found {
				t.Errorf("got %v %v; want %v %v", got, found, tt.want, tt.found)
			}
		})
	}
}

func TestSomebodyInSeveralGroupsWithNoneMainHasNoMainGroup(t *testing.T) {
	_, ok := MainGroup([]Member{{Group: uuid.New()}, {Group: uuid.New()}})
	if ok {
		t.Error("a main group was guessed for somebody in two groups with neither marked")
	}
	if _, ok := MainGroup(nil); ok {
		t.Error("somebody in no group has a main group")
	}
}

func TestAGroupWithNoHeadFallsBackToTheNearestHeadAbove(t *testing.T) {
	a := newAcme()
	heads, from := a.tree.Heads(a.nightShift, a.members)
	if !slices.Equal(heads, []uuid.UUID{a.joko}) || from != a.warehouse {
		t.Errorf("Night shift's heads %v from %v; want Joko from Warehouse", heads, from)
	}
	heads, from = a.tree.Heads(a.payroll, a.members)
	if !slices.Equal(heads, []uuid.UUID{a.hana}) || from != a.payroll {
		t.Errorf("Payroll's heads %v from %v; want its own head Hana", heads, from)
	}
	if heads, _ := a.tree.Heads(a.budget, a.members); heads != nil {
		t.Errorf("Budget committee has no head above it, got %v; want nobody", heads)
	}
}

func TestPeopleInAGroupIncludeThoseInGroupsInsideIt(t *testing.T) {
	a := newAcme()
	got := a.tree.People(a.finance, a.members)
	for _, p := range []uuid.UUID{a.rina, a.agus, a.budi, a.hana} {
		if !got[p] {
			t.Errorf("Finance is missing somebody in it or inside it: %v", p)
		}
	}
	if len(got) != 4 {
		t.Errorf("Finance has %d people; want 4, each once", len(got))
	}
}

func TestAMoveThatWouldMakeALoopOrGoTooDeepIsRefused(t *testing.T) {
	a := newAcme()
	tests := []struct {
		name          string
		group, parent uuid.UUID
		want          error
	}{
		{"into itself", a.finance, a.finance, ErrLoop},
		{"into a group inside it", a.financeAdmin, a.payroll, ErrLoop},
		{"into a group elsewhere", a.budget, a.warehouse, nil},
		{"to the top", a.payroll, uuid.Nil, nil},
		{"into a group of another organization", a.payroll, uuid.New(), ErrUnknownGroup},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := a.tree.CheckMove(tt.group, tt.parent); !errors.Is(err, tt.want) {
				t.Errorf("got %v; want %v", err, tt.want)
			}
		})
	}
}

func TestAChainDeeperThanTheLimitIsRefused(t *testing.T) {
	groups := make([]Group, 0, MaxDepth+1)
	parent := uuid.Nil
	for range MaxDepth {
		g := Group{ID: uuid.New(), Parent: parent}
		groups = append(groups, g)
		parent = g.ID
	}
	extra := Group{ID: uuid.New()}
	tree := New(append(groups, extra))
	if err := tree.CheckMove(extra.ID, groups[MaxDepth-2].ID); err != nil {
		t.Errorf("a move to depth %d was refused: %v", MaxDepth, err)
	}
	if err := tree.CheckMove(extra.ID, groups[MaxDepth-1].ID); !errors.Is(err, ErrTooDeep) {
		t.Errorf("a move to depth %d: %v; want ErrTooDeep", MaxDepth+1, err)
	}
}

// A loop written before loops were refused must not hang a walk.
func TestWalksStopAtALoopAlreadyInTheData(t *testing.T) {
	x, y := uuid.New(), uuid.New()
	tree := New([]Group{{ID: x, Parent: y}, {ID: y, Parent: x}})
	if got := len(tree.Chain(x)); got != 2 {
		t.Errorf("chain through a loop has %d groups; want 2", got)
	}
	if got := len(tree.Within(x)); got > 2 {
		t.Errorf("within through a loop has %d groups; want at most 2", got)
	}
}
