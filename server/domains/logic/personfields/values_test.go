package personfields_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
)

var projectFields = []entities.PersonField{
	{Key: "department", Label: "Department", Kind: "text"},
	{Key: "grade", Label: "Grade", Kind: "choice", Options: []string{"Staff", "Supervisor", "Manager"}},
	{Key: "unit_head", Label: "Unit head", Kind: "yes_no"},
	{Key: "reports_to", Label: "Reports to", Kind: "person"},
}

func TestAPersonsValuesAreCleanedAgainstTheProjectsFields(t *testing.T) {
	got, err := personfields.Clean(projectFields, map[string]string{
		"department": " Finance ", "grade": "manager", "unit_head": "TRUE", "reports_to": "",
	})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	want := map[string]string{"department": "Finance", "grade": "Manager", "unit_head": "yes", "reports_to": ""}
	if !maps.Equal(got, want) {
		t.Errorf("cleaned %v; want %v", got, want)
	}
}

func TestAValueThatDoesNotFitIsRefusedInWords(t *testing.T) {
	cases := map[string]struct {
		values  map[string]string
		wantErr string
	}{
		"unknown field":   {map[string]string{"location": "Jakarta"}, `no person field "location"`},
		"not a choice":    {map[string]string{"grade": "MGR"}, `"MGR" is not one of the choices for Grade`},
		"not yes or no":   {map[string]string{"unit_head": "maybe"}, "Unit head is yes or no"},
		"too long":        {map[string]string{"department": strings.Repeat("x", 256)}, "at most 255"},
		"control in text": {map[string]string{"department": "Fin\nance"}, "control character"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := personfields.Clean(projectFields, c.values)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err %v; want one saying %q", err, c.wantErr)
			}
		})
	}
}

func TestMergeSetsAndClears(t *testing.T) {
	got := personfields.Merge(
		map[string]string{"department": "Finance", "grade": "Staff"},
		map[string]string{"grade": "Manager", "department": "", "unit_head": "no"},
	)
	want := map[string]string{"grade": "Manager", "unit_head": "no"}
	if !maps.Equal(got, want) {
		t.Errorf("merged %v; want %v", got, want)
	}
}
