package people_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/repositories/pg"
)

func (w world) renameGroup(t *testing.T, group uuid.UUID, name string) (int, entities.OrganizationGroup, string) {
	t.Helper()
	code, raw := w.do(t, http.MethodPatch, w.orgGroupsPath("/"+group.String()), w.userToken, map[string]any{"name": name})
	var out struct {
		Group entities.OrganizationGroup `json:"group"`
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return code, out.Group, raw
}

func candidateGroupsOf(t *testing.T, w world, id uuid.UUID) []string {
	t.Helper()
	task, err := w.svc.GetTask(entities.WithTenantContext(t.Context(), w.tenant(t)), id)
	if err != nil {
		t.Fatalf("read task %s: %v", id, err)
	}
	var names []string
	for _, g := range task.CandidateGroups {
		names = append(names, g.Name)
	}
	return names
}

func candidateUsersOf(t *testing.T, w world, id uuid.UUID) []string {
	t.Helper()
	task, err := w.svc.GetTask(entities.WithTenantContext(t.Context(), w.tenant(t)), id)
	if err != nil {
		t.Fatalf("read task %s: %v", id, err)
	}
	var names []string
	for _, u := range task.CandidateUsers {
		names = append(names, u.Username)
	}
	return names
}

// TestARenamedUnitKeepsItsFormerName: a unit renamed keeps its old name as a
// former name. The tasks waiting for it follow it, a process naming the old
// name offers its work to it, a rule naming the old name finds its people,
// and an import naming the old team puts people in it. Nobody else can be
// given the name until it is forgotten.
func TestARenamedUnitKeepsItsFormerName(t *testing.T) {
	w := newWorld(t)
	finance := w.newOrgGroup(t, "Finance")
	w.joinGroup(t, finance, w.personID(t, "ada"), entities.GroupRoleMember)
	waiting := w.startTask(t, w.project, "before-the-rename", entities.Node{CandidateGroups: []*entities.Group{{Name: "Finance"}}})

	code, renamed, raw := w.renameGroup(t, finance, " Treasury ")
	if code != http.StatusOK || renamed.Name != "Treasury" || !slices.Equal(renamed.FormerNames, []string{"Finance"}) {
		t.Fatalf("rename Finance to Treasury: %d %s, want Treasury formerly Finance", code, raw)
	}
	if got := w.orgGroups(t)["Treasury"].FormerNames; !slices.Equal(got, []string{"Finance"}) {
		t.Fatalf("the list shows former names %v, want [Finance]", got)
	}

	t.Run("a task waiting for the unit follows it", func(t *testing.T) {
		if got := candidateGroupsOf(t, w, waiting.ID); !slices.Equal(got, []string{"Treasury"}) {
			t.Fatalf("the waiting task is offered to %v, want [Treasury]", got)
		}
	})

	t.Run("a process naming the old name offers its work to the unit", func(t *testing.T) {
		task := w.startTask(t, w.project, "after-the-rename", entities.Node{CandidateGroups: []*entities.Group{{Name: "Finance"}}})
		if got := candidateGroupsOf(t, w, task.ID); !slices.Equal(got, []string{"Treasury"}) {
			t.Fatalf("a new task naming Finance is offered to %v, want [Treasury]", got)
		}
	})

	t.Run("a rule naming the old name finds the unit's people", func(t *testing.T) {
		w.seedPerson(t, "grace", "grace@example.com")
		got := w.tryMatch(t, entities.PeopleMatch{Where: []entities.MatchCondition{group(entities.MatchInGroup, "Finance")}}, "grace")
		if strings.Join(got.Usernames, ",") != "ada" {
			t.Fatalf("in Finance = %+v, want ada", got)
		}
		fallback := w.tryMatch(t, entities.PeopleMatch{
			Where:         []entities.MatchCondition{group(entities.MatchInGroup, "Treasury"), {Field: entities.MatchUsername, Op: entities.MatchIs, Value: "nobody"}},
			FallbackGroup: "Finance",
		}, "grace")
		if fallback.FallbackGroup != "Treasury" {
			t.Fatalf("a fallback naming Finance = %+v, want Treasury", fallback)
		}
	})

	t.Run("an import naming the old team puts people in the unit", func(t *testing.T) {
		got, created, err := pg.NewWorkflowUserRepository(w.conn).EnsureGroup(entities.WithSystemContext(t.Context()), w.project, "Finance")
		if err != nil || created || got.ID != finance {
			t.Fatalf("naming Finance: %+v created=%v err=%v, want the renamed unit", got, created, err)
		}
	})

	t.Run("nobody else can be given the name", func(t *testing.T) {
		code, raw := w.do(t, http.MethodPost, w.orgGroupsPath(""), w.userToken, map[string]any{"name": "Finance"})
		if code != http.StatusBadRequest || !strings.Contains(raw, "former name") {
			t.Fatalf("make a new Finance: %d %s, want 400 naming the former name", code, raw)
		}
		other := w.newOrgGroup(t, "Audit")
		if code, _, raw := w.renameGroup(t, other, "Finance"); code != http.StatusBadRequest || !strings.Contains(raw, "former name") {
			t.Fatalf("rename Audit to Finance: %d %s, want 400 naming the former name", code, raw)
		}
		if code, _, raw := w.renameGroup(t, other, "Treasury"); code != http.StatusBadRequest {
			t.Fatalf("rename Audit to Treasury: %d %s, want 400", code, raw)
		}
	})

	t.Run("renamed back, the unit takes its name back", func(t *testing.T) {
		code, back, raw := w.renameGroup(t, finance, "Finance")
		if code != http.StatusOK || back.Name != "Finance" || !slices.Equal(back.FormerNames, []string{"Treasury"}) {
			t.Fatalf("rename back: %d %s, want Finance formerly Treasury", code, raw)
		}
	})

	t.Run("a forgotten former name reaches nobody and can be given again", func(t *testing.T) {
		path := w.orgGroupsPath("/" + finance.String() + "/former-names/" + url.PathEscape("Treasury"))
		if code, raw := w.do(t, http.MethodDelete, path, w.userToken, nil); code != http.StatusOK {
			t.Fatalf("forget Treasury: %d %s", code, raw)
		}
		if code, raw := w.do(t, http.MethodDelete, path, w.userToken, nil); code != http.StatusNotFound {
			t.Fatalf("forget Treasury twice: %d %s, want 404", code, raw)
		}
		if got := w.orgGroups(t)["Finance"].FormerNames; len(got) != 0 {
			t.Fatalf("former names after forgetting: %v, want none", got)
		}
		task := w.startTask(t, w.project, "after-forgetting", entities.Node{CandidateGroups: []*entities.Group{{Name: "Treasury"}}})
		if got := candidateGroupsOf(t, w, task.ID); !slices.Equal(got, []string{"Treasury"}) {
			t.Fatalf("a task naming a forgotten name is offered to %v, want [Treasury] as written", got)
		}
	})
}

// TestARenamedPersonKeepsTheirFormerUsername: a person renamed by an import
// keeps their old username as a former name. A process naming it gives them
// the work, nobody new can take it, and once it is forgotten it reaches
// nobody.
func TestARenamedPersonKeepsTheirFormerUsername(t *testing.T) {
	w := newWorld(t)
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	csv := func(body string) entities.DirectoryImport {
		return entities.DirectoryImport{Kind: "csv", CSV: []byte(body), MoveOpenTasks: true}
	}
	if _, err := w.svc.ImportDirectory(ctx, w.project, csv("external_id,username,email\nu-1,margaret,m@example.com\n")); err != nil {
		t.Fatalf("first import: %v", err)
	}
	summary, err := w.svc.ImportDirectory(ctx, w.project, csv("external_id,username,email\nu-1,m.hamilton,m@example.com\n"))
	if err != nil || summary.Renamed != 1 {
		t.Fatalf("rename: %+v %v", summary, err)
	}
	person := w.orgPerson(t, "m.hamilton")
	if !slices.Equal(person.FormerNames, []string{"margaret"}) {
		t.Fatalf("m.hamilton's former names are %v, want [margaret]", person.FormerNames)
	}

	t.Run("a process naming the old username gives them the work", func(t *testing.T) {
		held := w.startTask(t, w.project, "held-by-margaret", entities.Node{Assignee: "margaret"})
		if who, _ := w.holder(t, held.ID); who != "m.hamilton" {
			t.Fatalf("a task assigned to margaret is %q's, want m.hamilton's", who)
		}
		offered := w.startTask(t, w.project, "offered-to-margaret", entities.Node{
			CandidateUsers: []*entities.User{{Username: "margaret"}, {Username: "grace"}},
		})
		if got := candidateUsersOf(t, w, offered.ID); !slices.Equal(got, []string{"m.hamilton", "grace"}) {
			t.Fatalf("a task offered to margaret is offered to %v, want m.hamilton and grace", got)
		}
	})

	t.Run("a rule naming the old username finds them", func(t *testing.T) {
		got := w.tryMatch(t, entities.PeopleMatch{Where: []entities.MatchCondition{{Field: entities.MatchUsername, Op: entities.MatchIs, Value: "margaret"}}}, "ada")
		if strings.Join(got.Usernames, ",") != "m.hamilton" {
			t.Fatalf("username is margaret = %+v, want m.hamilton", got)
		}
	})

	t.Run("nobody new can take the old username", func(t *testing.T) {
		summary, err := w.svc.ImportDirectory(ctx, w.project, csv("external_id,username,email\nu-2,margaret,other@example.com\n"))
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		if summary.Created != 0 || len(summary.Problems) != 1 || !strings.Contains(summary.Problems[0].Reason, "former name") {
			t.Fatalf("a new margaret should be refused naming the former name, got %+v", summary)
		}
	})

	t.Run("a forgotten username reaches nobody", func(t *testing.T) {
		path := "/api/v1/organizations/" + w.org.String() + "/people/" + person.ID.String() + "/former-names/margaret"
		if code, raw := w.do(t, http.MethodDelete, path, w.userToken, nil); code != http.StatusOK {
			t.Fatalf("forget margaret: %d %s", code, raw)
		}
		held := w.startTask(t, w.project, "after-forgetting", entities.Node{Assignee: "margaret"})
		if who, _ := w.holder(t, held.ID); who != "margaret" {
			t.Fatalf("a task assigned to a forgotten name is %q's, want margaret's as written", who)
		}
	})
}
