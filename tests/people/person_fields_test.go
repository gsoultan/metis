package people_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/tests/testutils"
)

func (w world) defineField(t *testing.T, key string, body map[string]any) (int, string) {
	t.Helper()
	return w.do(t, http.MethodPut, "/api/v1/person-fields/"+key+"?project_id="+w.project.String(), w.userToken, body)
}

func (w world) setFields(t *testing.T, token string, person uuid.UUID, fields map[string]string) (int, string) {
	t.Helper()
	return w.do(t, http.MethodPut, "/api/v1/participants/"+person.String()+"/fields?project_id="+w.project.String(), token,
		map[string]any{"fields": fields})
}

func (w world) fieldsOf(t *testing.T, username string) map[string]string {
	t.Helper()
	people, err := w.svc.ListWorkflowUsers(entities.WithTenantContext(t.Context(), w.tenant(t)), w.project, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range people {
		if p.Username == username {
			return p.Fields
		}
	}
	t.Fatalf("no person %s", username)
	return nil
}

func (w world) defineDepartmentAndGrade(t *testing.T) {
	t.Helper()
	if code, body := w.defineField(t, "department", map[string]any{"label": "Department", "kind": "text"}); code != http.StatusOK {
		t.Fatalf("define department: %d %s", code, body)
	}
	if code, body := w.defineField(t, "grade", map[string]any{
		"label": "Grade", "kind": "choice", "options": []string{"Staff", "Supervisor", "Manager"},
	}); code != http.StatusOK {
		t.Fatalf("define grade: %d %s", code, body)
	}
}

// An administrator defines the facts a project keeps about its people and
// sets a person's values; a value that does not fit the field is refused,
// and deleting a field takes everybody's value for it away with it.
func TestPersonFieldsAreDefinedAndSetByWhoeverManagesPeople(t *testing.T) {
	w := newWorld(t)
	w.defineDepartmentAndGrade(t)
	ada := w.personID(t, "ada")

	code, body := w.do(t, http.MethodGet, "/api/v1/person-fields?project_id="+w.project.String(), w.userToken, nil)
	var listed struct {
		Fields []entities.PersonField `json:"fields"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &listed) != nil || len(listed.Fields) != 2 ||
		listed.Fields[0].Key != "department" || listed.Fields[1].Key != "grade" {
		t.Fatalf("list the fields: %d %s; want department then grade", code, body)
	}

	if code, body := w.setFields(t, w.userToken, ada, map[string]string{"department": "Finance", "grade": "manager"}); code != http.StatusOK {
		t.Fatalf("set ada's fields: %d %s", code, body)
	}
	if got, want := w.fieldsOf(t, "ada"), map[string]string{"department": "Finance", "grade": "Manager"}; !maps.Equal(got, want) {
		t.Fatalf("ada's fields %v; want %v, the grade in its option's spelling", got, want)
	}

	for name, fields := range map[string]map[string]string{
		"a grade that is not a choice": {"grade": "MGR"},
		"a field the project lacks":    {"location": "Jakarta"},
	} {
		if code, body := w.setFields(t, w.userToken, ada, fields); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s; want 400", name, code, body)
		}
	}
	if code, body := w.defineField(t, "grade", map[string]any{"label": "Grade", "kind": "text"}); code != http.StatusBadRequest ||
		!strings.Contains(body, "stays one") {
		t.Errorf("changing grade's kind: %d %s; want 400 saying it stays a choice", code, body)
	}

	if code, body := w.setFields(t, w.userToken, ada, map[string]string{"department": ""}); code != http.StatusOK {
		t.Fatalf("clear ada's department: %d %s", code, body)
	}
	if got := w.fieldsOf(t, "ada"); !maps.Equal(got, map[string]string{"grade": "Manager"}) {
		t.Fatalf("after clearing the department ada has %v", got)
	}

	if code, body := w.do(t, http.MethodDelete, "/api/v1/person-fields/grade?project_id="+w.project.String(), w.userToken, nil); code != http.StatusOK {
		t.Fatalf("delete grade: %d %s", code, body)
	}
	if got := w.fieldsOf(t, "ada"); len(got) != 0 {
		t.Errorf("after grade was deleted ada still has %v", got)
	}
}

// A person cannot set their own fields, or anybody's: steps route work by
// them, so a person who could would choose who approves their requests.
func TestAPersonCannotSetFields(t *testing.T) {
	w := newWorld(t)
	w.defineDepartmentAndGrade(t)
	ada := w.personID(t, "ada")
	personToken := w.signIn(t)

	if code, body := w.setFields(t, personToken, ada, map[string]string{"grade": "Manager"}); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Fatalf("ada setting her own grade: %d %s; want it refused", code, body)
	}
	if code, body := w.do(t, http.MethodPut, "/api/v1/person-fields/grade?project_id="+w.project.String(), personToken,
		map[string]any{"label": "Grade", "kind": "choice", "options": []string{"Manager"}}); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Fatalf("ada redefining grade: %d %s; want it refused", code, body)
	}
	if got := w.fieldsOf(t, "ada"); len(got) != 0 {
		t.Errorf("ada has fields %v after being refused", got)
	}
}

// deployOneStep deploys a one-task process.
func (w world) deployOneStep(t *testing.T, key string) {
	t.Helper()
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	def := &entities.ProcessDefinition{
		Project: &entities.Project{ID: w.project}, Key: key, Name: key,
		Nodes: []*entities.Node{
			{ID: "start", Type: entities.StartEvent, Outgoing: []string{"f1"}},
			{ID: "approve", Name: "Approve", Type: entities.UserTask, Assignee: "dana",
				Properties: testutils.FormDeclaring("approved", entities.StarterVariable), Incoming: []string{"f1"}, Outgoing: []string{"f2"}},
			{ID: "end", Type: entities.EndEvent, Incoming: []string{"f2"}},
		},
		Flows: []*entities.SequenceFlow{
			{ID: "f1", SourceRef: "start", TargetRef: "approve"},
			{ID: "f2", SourceRef: "approve", TargetRef: "end"},
		},
	}
	if _, err := w.svc.CreateDefinition(ctx, def); err != nil {
		t.Fatalf("deploy %s: %v", key, err)
	}
}

func (w world) start(t *testing.T, key string, vars map[string]any) (int, string, uuid.UUID) {
	t.Helper()
	code, body := w.do(t, http.MethodPost, "/api/v1/process/start", w.userToken, map[string]any{
		"project_id": w.project.String(), "definition_key": key, "variables": vars,
	})
	var out struct {
		InstanceID uuid.UUID `json:"instance_id"`
	}
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("read the start: %v", err)
		}
	}
	return code, body, out.InstanceID
}

// A run records who started it from their sign-in, and keeps them as People
// had them then: a later change to their fields does not change the run.
func TestARunKeepsWhoStartedItAsTheyWereThen(t *testing.T) {
	w := newWorld(t)
	w.defineDepartmentAndGrade(t)
	dana := w.seedPerson(t, "dana", "dana@example.com")
	w.seedGroup(t, "finance", dana)
	if code, body := w.setFields(t, w.userToken, dana, map[string]string{"department": "Finance", "grade": "Staff"}); code != http.StatusOK {
		t.Fatalf("set dana's fields: %d %s", code, body)
	}
	w.deployOneStep(t, "purchase")

	code, body, id := w.start(t, "purchase", map[string]any{"amount": 1400})
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, body)
	}
	if code, body := w.setFields(t, w.userToken, dana, map[string]string{"department": "Sales"}); code != http.StatusOK {
		t.Fatalf("move dana to sales: %d %s", code, body)
	}

	instance, err := w.svc.GetInstance(entities.WithTenantContext(t.Context(), w.tenant(t)), id)
	if err != nil {
		t.Fatal(err)
	}
	if instance.StartedBy != "dana" {
		t.Errorf("started by %q; want dana, from her sign-in", instance.StartedBy)
	}
	starter, ok := instance.Variables[entities.StarterVariable].(map[string]any)
	if !ok {
		t.Fatalf("the run has no starter: %v", instance.Variables)
	}
	if starter["username"] != "dana" || starter["department"] != "Finance" || starter["grade"] != "Staff" {
		t.Errorf("starter %v; want dana, Finance, Staff as she was when she started it", starter)
	}
	if teams, _ := starter["teams"].([]any); len(teams) != 1 || teams[0] != "finance" {
		t.Errorf("starter's teams %v; want [finance]", starter["teams"])
	}
}

// Nobody says who started a run but the sign-in: a start, or a task's
// completion, that sends a starter is refused, even when the step's form has
// a field of that name.
func TestTheStarterCannotBeSent(t *testing.T) {
	w := newWorld(t)
	w.deployOneStep(t, "purchase")

	code, body, _ := w.start(t, "purchase", map[string]any{entities.StarterVariable: map[string]any{"grade": "Manager"}})
	if code != http.StatusBadRequest || !strings.Contains(body, "kept by Metis") {
		t.Fatalf("a start sending a starter: %d %s; want 400 saying it is kept by Metis", code, body)
	}

	code, body, id := w.start(t, "purchase", nil)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, body)
	}
	ctx := entities.WithTenantContext(t.Context(), w.tenant(t))
	tasks, err := w.svc.ListTasks(ctx, w.project)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if task.Instance == nil || task.Instance.ID != id {
			continue
		}
		err := w.svc.CompleteTask(ctx, task.ID, "dana", map[string]any{"approved": true, entities.StarterVariable: "dana"})
		if err == nil || !strings.Contains(err.Error(), "kept by Metis") {
			t.Fatalf("a completion sending a starter: %v; want it refused", err)
		}
		return
	}
	t.Fatal("the run opened no task")
}
