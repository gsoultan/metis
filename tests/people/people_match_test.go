package people_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// staffDirectory defines department, grade and reports_to, and seeds dana
// (who starts the runs: Finance, Staff, reporting to agus) and her
// colleagues.
func (w world) staffDirectory(t *testing.T) map[string]uuid.UUID {
	t.Helper()
	w.defineDepartmentAndGrade(t)
	if code, body := w.defineField(t, "reports_to", map[string]any{"label": "Reports to", "kind": "person"}); code != http.StatusOK {
		t.Fatalf("define reports_to: %d %s", code, body)
	}
	people := map[string]map[string]string{
		"dana": {"department": "Finance", "grade": "Staff", "reports_to": "agus"},
		"agus": {"department": "Finance", "grade": "Manager"},
		"hana": {"department": "finance", "grade": "Supervisor"},
		"tono": {"department": "Sales", "grade": "Manager"},
		"sari": {"department": "Sales", "grade": "Staff"},
	}
	ids := map[string]uuid.UUID{}
	for username, fields := range people {
		ids[username] = w.seedPerson(t, username, username+"@example.com")
		if code, body := w.setFields(t, w.userToken, ids[username], fields); code != http.StatusOK {
			t.Fatalf("set %s's fields: %d %s", username, code, body)
		}
	}
	return ids
}

// deployMatch deploys a process whose first step is dana's and whose second
// is offered to the people who match rule.
func (w world) deployMatch(t *testing.T, key string, rule entities.PeopleMatch) error {
	t.Helper()
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	def := &entities.ProcessDefinition{
		Project: &entities.Project{ID: w.project}, Key: key, Name: key,
		Nodes: []*entities.Node{
			{ID: "start", Type: entities.StartEvent, Outgoing: []string{"f1"}},
			{ID: "submit", Name: "Submit", Type: entities.UserTask, Assignee: "dana", Incoming: []string{"f1"}, Outgoing: []string{"f2"}},
			{ID: "approve", Name: "Approve", Type: entities.UserTask, Incoming: []string{"f2"}, Outgoing: []string{"f3"},
				Properties: map[string]any{entities.PeopleMatchProperty: rule}},
			{ID: "end", Type: entities.EndEvent, Incoming: []string{"f3"}},
		},
		Flows: []*entities.SequenceFlow{
			{ID: "f1", SourceRef: "start", TargetRef: "submit"},
			{ID: "f2", SourceRef: "submit", TargetRef: "approve"},
			{ID: "f3", SourceRef: "approve", TargetRef: "end"},
		},
	}
	_, err := w.svc.CreateDefinition(ctx, def)
	return err
}

// approval starts key as dana, runs change before dana submits, and returns
// the approval task the submission opened.
func (w world) approval(t *testing.T, key string, change func()) entities.Task {
	t.Helper()
	return w.approvalWith(t, key, nil, change)
}

// approvalWith is approval for a request carrying vars.
func (w world) approvalWith(t *testing.T, key string, vars map[string]any, change func()) entities.Task {
	t.Helper()
	code, body, id := w.start(t, key, vars)
	if code != http.StatusOK {
		t.Fatalf("start %s: %d %s", key, code, body)
	}
	if change != nil {
		change()
	}
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	submit := w.openTask(t, id, "submit")
	if err := w.svc.CompleteTask(ctx, submit.ID, "dana", nil); err != nil {
		t.Fatalf("dana submits: %v", err)
	}
	return w.openTask(t, id, "approve")
}

func (w world) openTask(t *testing.T, instance uuid.UUID, node string) entities.Task {
	t.Helper()
	tasks, err := w.svc.ListTasks(entities.WithTenantContext(t.Context(), w.tenant(t)), w.project)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if task.Instance != nil && task.Instance.ID == instance && task.NodeID() == node && task.Status != entities.TaskCompleted {
			return task
		}
	}
	t.Fatalf("the run has no open %s task", node)
	return entities.Task{}
}

func candidates(task entities.Task) string {
	var names []string
	for _, u := range task.CandidateUsers {
		names = append(names, u.Username)
	}
	slices.Sort(names)
	return strings.Join(names, ",")
}

func groups(task entities.Task) string {
	var names []string
	for _, g := range task.CandidateGroups {
		names = append(names, g.Name)
	}
	return strings.Join(names, ",")
}

func rule(conditions ...entities.MatchCondition) entities.PeopleMatch {
	return entities.PeopleMatch{Where: conditions}
}

var (
	managerOrAbove     = entities.MatchCondition{Field: "grade", Op: entities.MatchAtLeast, Value: "Manager"}
	startersDepartment = entities.MatchCondition{Field: "department", Op: entities.MatchSameAsStarter}
)

// A step offered to people who match goes to the managers in the starter's
// department, as People has them, and never to the starter herself.
func TestAStepIsOfferedToThePeopleWhoMatch(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)

	if err := w.deployMatch(t, "managers", rule(managerOrAbove, startersDepartment)); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "managers", nil)); got != "agus" {
		t.Errorf("offered to %q; want agus, the manager in Finance", got)
	}

	if err := w.deployMatch(t, "department", rule(startersDepartment)); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "department", nil)); got != "agus,hana" {
		t.Errorf("offered to %q; want agus and hana, Finance in any spelling, never dana who asked", got)
	}

	manager := rule(entities.MatchCondition{Field: "username", Op: entities.MatchSameAsStarter, StarterField: "reports_to"})
	if err := w.deployMatch(t, "manager", manager); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "manager", nil)); got != "agus" {
		t.Errorf("the starter's manager is %q; want agus", got)
	}
}

// The starter's details are read as they were when the run started, unless
// the step says to read them as they are now.
func TestTheStartersDetailsAtStartOrNow(t *testing.T) {
	w := newWorld(t)
	ids := w.staffDirectory(t)
	moveDana := func() {
		if code, body := w.setFields(t, w.userToken, ids["dana"], map[string]string{"department": "Sales"}); code != http.StatusOK {
			t.Fatalf("move dana to Sales: %d %s", code, body)
		}
	}

	if err := w.deployMatch(t, "at-start", rule(managerOrAbove, startersDepartment)); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "at-start", moveDana)); got != "agus" {
		t.Errorf("read at start, offered to %q; want agus, Finance's manager, where dana was when she asked", got)
	}

	now := rule(managerOrAbove, startersDepartment)
	now.StarterDetails = entities.StarterNow
	if err := w.deployMatch(t, "now", now); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "now", moveDana)); got != "tono" {
		t.Errorf("read now, offered to %q; want tono, the manager of Sales where dana is now", got)
	}
}

// Nobody matching goes to the rule's fallback team, or to nobody named, which
// is the operators'. Never to everyone.
func TestNobodyMatching(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	nobody := rule(entities.MatchCondition{Field: "department", Op: entities.MatchIs, Value: "Legal"})

	withFallback := nobody
	withFallback.FallbackGroup = "approvers"
	if err := w.deployMatch(t, "fallback", withFallback); err != nil {
		t.Fatal(err)
	}
	task := w.approval(t, "fallback", nil)
	if candidates(task) != "" || groups(task) != "approvers" {
		t.Errorf("offered to %q and %q; want the approvers team only", candidates(task), groups(task))
	}

	if err := w.deployMatch(t, "stuck", nobody); err != nil {
		t.Fatal(err)
	}
	task = w.approval(t, "stuck", nil)
	if !task.FallsToOperators() {
		t.Errorf("offered to %q and %q; want nobody named", candidates(task), groups(task))
	}
}

// A process naming a field the project does not keep, or a grade that is not
// a grade, is refused when it is deployed.
func TestARuleIsCheckedWhenDeployed(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	for name, r := range map[string]entities.PeopleMatch{
		"an unknown field":  rule(entities.MatchCondition{Field: "office", Op: entities.MatchIs, Value: "HQ"}),
		"an unknown grade":  rule(entities.MatchCondition{Field: "grade", Op: entities.MatchAtLeast, Value: "Director"}),
		"no conditions":     {},
		"an unknown moment": {Where: []entities.MatchCondition{managerOrAbove}, StarterDetails: "yesterday"},
	} {
		err := w.deployMatch(t, "bad", r)
		if err == nil {
			t.Errorf("%s: deployed", name)
		}
	}
}

// Through the People routes: dana submits from her own sign-in, which opens
// the approval for the people who match, and agus, who matches, approves it.
func TestAPersonWhoMatchesDoesTheStep(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	if err := w.deployMatch(t, "managers", rule(managerOrAbove, startersDepartment)); err != nil {
		t.Fatal(err)
	}
	code, body, id := w.start(t, "managers", nil)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, body)
	}
	submit := w.openTask(t, id, "submit")
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/tasks/"+submit.ID.String()+"/complete", w.signInAs(t, "dana"),
		map[string]any{"variables": map[string]any{}}); code != http.StatusOK {
		t.Fatalf("dana submits from her sign-in: %d %s", code, body)
	}
	approve := w.openTask(t, id, "approve")
	if got := candidates(approve); got != "agus" {
		t.Fatalf("offered to %q; want agus", got)
	}
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/tasks/"+approve.ID.String()+"/complete", w.signInAs(t, "tono"),
		map[string]any{"variables": map[string]any{}}); code == http.StatusOK {
		t.Fatalf("tono, who does not match, approved: %d %s", code, body)
	}
	if code, body := w.do(t, http.MethodPost, "/api/v1/people/tasks/"+approve.ID.String()+"/complete", w.signInAs(t, "agus"),
		map[string]any{"variables": map[string]any{}}); code != http.StatusOK {
		t.Fatalf("agus approves: %d %s", code, body)
	}
}

// A rule may let the starter match, and may leave out whoever already
// decided on the run.
func TestTheStarterAndEarlierDeciders(t *testing.T) {
	w := newWorld(t)
	w.staffDirectory(t)
	withStarter := rule(startersDepartment)
	withStarter.IncludeStarter = true
	if err := w.deployMatch(t, "with-starter", withStarter); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "with-starter", nil)); got != "agus,dana,hana" {
		t.Errorf("offered to %q; want dana among them, as the rule allows", got)
	}

	newDecider := withStarter
	newDecider.ExcludeDeciders = true
	if err := w.deployMatch(t, "new-decider", newDecider); err != nil {
		t.Fatal(err)
	}
	if got := candidates(w.approval(t, "new-decider", nil)); got != "agus,hana" {
		t.Errorf("offered to %q; want dana left out, having submitted", got)
	}
}
