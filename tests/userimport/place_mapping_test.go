package userimport_test

import (
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/logic/userimport"
)

// A source's own "title" or "department" is not read unasked: only a mapping
// that names the unit, title, manager or roles places anybody.
func TestWhereAPersonSitsIsReadOnlyWhenMapped(t *testing.T) {
	doc := []byte(`[{"username":"ada","title":"Lead","unit":"Finance","roles":["Approver"]}]`)

	unmapped, err := userimport.FromJSONWith(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if place := unmapped.Rows[0].Place; place.Placed || place.RolesSet || place.Title != "" {
		t.Fatalf("an unmapped source should place nobody, got %+v", place)
	}

	mapped, err := userimport.FromJSONWith(doc, userimport.Mapping{"unit": "unit", "title": "title", "roles": "roles"})
	if err != nil {
		t.Fatal(err)
	}
	place := mapped.Rows[0].Place
	if !place.Placed || place.Unit != "Finance" || place.Title != "Lead" || !place.RolesSet || len(place.Roles) != 1 {
		t.Fatalf("a mapped source should place ada, got %+v", place)
	}
}

// A title or manager with no unit to hold it is refused, rather than
// dropped where nobody sees it.
func TestATitleWithNoUnitIsRefused(t *testing.T) {
	result, err := userimport.FromJSONWith([]byte(`[{"username":"ada","job":"Lead"}]`), userimport.Mapping{"title": "job"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 0 || len(result.Problems) != 1 || !strings.Contains(result.Problems[0].Reason, "no unit") {
		t.Fatalf("ada's row should be refused for having no unit, got %+v", result)
	}
}

// The fields a mapping can name include where a person sits.
func TestTheMappableFieldsIncludeAPersonsPlace(t *testing.T) {
	fields := strings.Join(userimport.Fields(), ",")
	for _, want := range []string{"unit", "title", "reports_to", "roles"} {
		if !strings.Contains(fields, want) {
			t.Errorf("%s should be mappable, got %s", want, fields)
		}
	}
}
