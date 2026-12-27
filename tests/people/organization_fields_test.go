package people_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func organizationFieldsPath(org uuid.UUID, key string) string {
	path := "/api/v1/organizations/" + org.String() + "/person-fields"
	if key != "" {
		path += "/" + key
	}
	return path
}

func (w world) fieldKeys(t *testing.T, path, token string) []string {
	t.Helper()
	code, body := w.do(t, http.MethodGet, path, token, nil)
	var listed struct {
		Fields []entities.PersonField `json:"fields"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &listed) != nil {
		t.Fatalf("list the fields at %s: %d %s", path, code, body)
	}
	keys := make([]string, 0, len(listed.Fields))
	for _, f := range listed.Fields {
		keys = append(keys, f.Key)
	}
	return keys
}

// The fields are the organization's: one defined from a project is every
// project's, one defined on the organization is too, a key means one field
// whichever project saves it, and deleting it from the organization takes
// everybody's value for it away.
func TestPersonFieldsAreTheOrganizations(t *testing.T) {
	w := newWorld(t)
	w.defineDepartmentAndGrade(t)
	purchasing := w.newProject(t, w.org, "Purchasing")

	if got := w.fieldKeys(t, "/api/v1/person-fields?project_id="+purchasing.String(), w.userToken); !equalKeys(got, "department", "grade") {
		t.Fatalf("Purchasing's fields are %v; want the ones Purchase Approval defined, department and grade", got)
	}
	if got := w.fieldKeys(t, organizationFieldsPath(w.org, ""), w.userToken); !equalKeys(got, "department", "grade") {
		t.Fatalf("the organization's fields are %v; want department and grade", got)
	}

	if code, body := w.do(t, http.MethodPut, organizationFieldsPath(w.org, "location"), w.userToken,
		map[string]any{"label": "Location", "kind": "text"}); code != http.StatusOK {
		t.Fatalf("define location on the organization: %d %s", code, body)
	}
	if got := w.fieldKeys(t, "/api/v1/person-fields?project_id="+w.project.String(), w.userToken); !equalKeys(got, "department", "grade", "location") {
		t.Fatalf("Purchase Approval's fields are %v; want the organization's location too", got)
	}

	if code, body := w.do(t, http.MethodPut, "/api/v1/person-fields/grade?project_id="+purchasing.String(), w.userToken,
		map[string]any{"label": "Grade", "kind": "text"}); code != http.StatusBadRequest || !strings.Contains(body, "stays one") {
		t.Fatalf("Purchasing redefining grade as text: %d %s; want 400, it is the organization's choice field", code, body)
	}
	if code, body := w.do(t, http.MethodPut, organizationFieldsPath(w.org, "grade"), w.userToken,
		map[string]any{"label": "Level", "kind": "choice", "options": []string{"Staff", "Supervisor", "Manager", "Director"}}); code != http.StatusOK {
		t.Fatalf("rename grade on the organization: %d %s", code, body)
	}

	ada := w.personID(t, "ada")
	if code, body := w.setFields(t, w.userToken, ada, map[string]string{"grade": "Director", "location": "Jakarta"}); code != http.StatusOK {
		t.Fatalf("set ada's fields: %d %s", code, body)
	}
	if code, body := w.do(t, http.MethodDelete, organizationFieldsPath(w.org, "grade"), w.userToken, nil); code != http.StatusOK {
		t.Fatalf("delete grade on the organization: %d %s", code, body)
	}
	if got := w.fieldsOf(t, "ada"); !maps.Equal(got, map[string]string{"location": "Jakarta"}) {
		t.Errorf("after grade was deleted ada has %v; want only her location", got)
	}
	if code, body := w.do(t, http.MethodDelete, organizationFieldsPath(w.org, "grade"), w.userToken, nil); code != http.StatusNotFound {
		t.Errorf("delete grade again: %d %s; want 404", code, body)
	}
}

// Another organization's administrator neither reads nor changes the
// organization's fields, and a person signed in to their inbox changes none.
func TestAnOrganizationsFieldsAreItsOwn(t *testing.T) {
	w := newWorld(t)
	w.defineDepartmentAndGrade(t)
	_, _, globex := w.otherOrganization(t, "Globex", "gina")

	if code, body := w.do(t, http.MethodGet, organizationFieldsPath(w.org, ""), globex, nil); code != http.StatusNotFound {
		t.Errorf("Globex reading Acme's fields: %d %s; want 404", code, body)
	}
	if code, body := w.do(t, http.MethodPut, organizationFieldsPath(w.org, "salary"), globex,
		map[string]any{"label": "Salary", "kind": "number"}); code != http.StatusNotFound {
		t.Errorf("Globex defining a field of Acme's: %d %s; want 404", code, body)
	}
	if code, body := w.do(t, http.MethodDelete, organizationFieldsPath(w.org, "grade"), globex, nil); code != http.StatusNotFound {
		t.Errorf("Globex deleting Acme's grade: %d %s; want 404", code, body)
	}
	personToken := w.signIn(t)
	if code, body := w.do(t, http.MethodPut, organizationFieldsPath(w.org, "grade"), personToken,
		map[string]any{"label": "Grade", "kind": "choice", "options": []string{"Manager"}}); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Errorf("ada redefining grade on the organization: %d %s; want it refused", code, body)
	}
	if got := w.fieldKeys(t, organizationFieldsPath(w.org, ""), w.userToken); !equalKeys(got, "department", "grade") {
		t.Errorf("after the refusals the organization's fields are %v", got)
	}
}

func equalKeys(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
