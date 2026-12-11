package userimport_test

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// An import reads the person fields its mapping names into each person, in
// the spelling the field keeps; a row whose value does not fit is reported
// and the rest still land; and a field the mapping leaves out is left alone.
func TestAnImportReadsPersonFieldsTheMappingNames(t *testing.T) {
	ctx, svc, projectID := fixture(t)
	for _, field := range []entities.PersonField{
		{Key: "department", Label: "Department", Kind: entities.PersonFieldText},
		{Key: "grade", Label: "Grade", Kind: entities.PersonFieldChoice, Options: []string{"Staff", "Supervisor", "Manager"}},
	} {
		if _, err := svc.SavePersonField(ctx, projectID, field, "dana"); err != nil {
			t.Fatalf("define %s: %v", field.Key, err)
		}
	}

	summary, err := svc.ImportDirectory(ctx, projectID, entities.DirectoryImport{
		Kind: "csv",
		CSV: []byte(`login,dept,level
agus,Finance,manager
hana,Finance,SPV
`),
		Mapping: map[string]string{"username": "login", "field.department": "dept", "field.grade": "level"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if summary.Created != 1 || len(summary.Problems) != 1 || !strings.Contains(summary.Problems[0].Reason, `"SPV" is not one of the choices`) {
		t.Fatalf("summary %+v; want agus created and hana's grade reported", summary)
	}
	if got := fieldsOf(ctx, t, svc, projectID, "agus"); !maps.Equal(got, map[string]string{"department": "Finance", "grade": "Manager"}) {
		t.Fatalf("agus has %v; want Finance and Manager", got)
	}

	// A second source that maps only the department leaves the grade alone.
	if _, err := svc.ImportDirectory(ctx, projectID, entities.DirectoryImport{
		Kind: "csv", CSV: []byte("username,dept\nagus,Treasury\n"),
		Mapping: map[string]string{"field.department": "dept"},
	}); err != nil {
		t.Fatalf("second import: %v", err)
	}
	if got := fieldsOf(ctx, t, svc, projectID, "agus"); !maps.Equal(got, map[string]string{"department": "Treasury", "grade": "Manager"}) {
		t.Fatalf("after the second import agus has %v; want Treasury and still Manager", got)
	}
}

func fieldsOf(ctx context.Context, t *testing.T, svc interface {
	ListWorkflowUsers(context.Context, uuid.UUID, int) ([]entities.WorkflowUser, error)
}, projectID uuid.UUID, username string) map[string]string {
	t.Helper()
	people, err := svc.ListWorkflowUsers(ctx, projectID, 100)
	if err != nil {
		t.Fatalf("list people: %v", err)
	}
	for _, person := range people {
		if person.Username == username {
			return person.Fields
		}
	}
	t.Fatalf("%s was not imported", username)
	return nil
}
