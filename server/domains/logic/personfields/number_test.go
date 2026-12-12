package personfields

import (
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

// A number is kept in one spelling, so a value from a sheet and one typed
// on a page compare as the same number.
func TestANumberIsKeptInOneSpelling(t *testing.T) {
	limit := []entities.PersonField{{Key: "limit", Label: "Approval limit", Kind: entities.PersonFieldNumber}}
	for typed, want := range map[string]string{"1,000,000": "1000000", " 2.50 ": "2.5", "-3": "-3", "1_000": "1000"} {
		got, err := Clean(limit, map[string]string{"limit": typed})
		if err != nil || got["limit"] != want {
			t.Errorf("%q is kept as %q (%v); want %q", typed, got["limit"], err, want)
		}
	}
	for _, typed := range []string{"lots", "1e400", "NaN"} {
		if _, err := Clean(limit, map[string]string{"limit": typed}); err == nil {
			t.Errorf("%q was kept as a number", typed)
		}
	}
	if _, err := Normalize(entities.PersonField{Key: "limit", Label: "Approval limit", Kind: entities.PersonFieldNumber}); err != nil {
		t.Errorf("a number field was refused: %v", err)
	}
}
