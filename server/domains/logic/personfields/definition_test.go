package personfields_test

import (
	"strings"
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
	"github.com/gsoultan/metis/server/domains/logic/personfields"
)

func TestAFieldIsNormalizedOrRefusedInWords(t *testing.T) {
	cases := []struct {
		name    string
		field   entities.PersonField
		wantErr string
	}{
		{"text", entities.PersonField{Key: "location", Label: " Location ", Kind: "text"}, ""},
		{"choice", entities.PersonField{Key: "grade", Label: "Grade", Kind: "choice", Options: []string{" Staff", "Manager "}}, ""},
		{"key with a capital", entities.PersonField{Key: "Grade", Label: "Grade", Kind: "text"}, "not usable"},
		{"key with a dot", entities.PersonField{Key: "a.b", Label: "A", Kind: "text"}, "not usable"},
		{"reserved key", entities.PersonField{Key: "username", Label: "User", Kind: "text"}, "kept for who started"},
		{"no label", entities.PersonField{Key: "unit", Label: " ", Kind: "text"}, "label is empty"},
		{"unknown kind", entities.PersonField{Key: "unit", Label: "Unit", Kind: "list"}, "not a kind"},
		{"choice with no options", entities.PersonField{Key: "unit", Label: "Unit", Kind: "choice"}, "at least one option"},
		{"options on text", entities.PersonField{Key: "unit", Label: "Unit", Kind: "text", Options: []string{"A"}}, "only a choice field"},
		{"option twice", entities.PersonField{Key: "unit", Label: "Unit", Kind: "choice", Options: []string{"Treasury", "treasury"}}, "listed twice"},
		{"control character", entities.PersonField{Key: "unit", Label: "Unit\x07", Kind: "text"}, "control character"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := personfields.Normalize(c.field)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if got.Label != strings.TrimSpace(c.field.Label) {
					t.Errorf("label %q; want it trimmed", got.Label)
				}
				for _, option := range got.Options {
					if option != strings.TrimSpace(option) {
						t.Errorf("option %q kept its spaces", option)
					}
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err %v; want one saying %q", err, c.wantErr)
			}
		})
	}
}
