package participant

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func TestSetPeopleScopeRequestReadsUnitsAsGroups(t *testing.T) {
	finance := uuid.New()
	sales := uuid.New()
	cases := []struct {
		name       string
		body       string
		wantMode   string
		wantGroups []uuid.UUID
	}{
		{"units mode and key", `{"mode":"units","units":["` + finance.String() + `"],"people":[]}`, entities.PeopleScopeGroups, []uuid.UUID{finance}},
		{"groups mode and key", `{"mode":"groups","groups":["` + finance.String() + `"],"people":[]}`, entities.PeopleScopeGroups, []uuid.UUID{finance}},
		{"groups win when both are sent", `{"mode":"groups","groups":["` + finance.String() + `"],"units":["` + sales.String() + `"]}`, entities.PeopleScopeGroups, []uuid.UUID{finance}},
		{"other modes are left alone", `{"mode":"everyone"}`, entities.PeopleScopeEveryone, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req SetPeopleScopeRequest
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatalf("decode: %v", err)
			}
			got := req.scope()
			if got.Mode != tc.wantMode {
				t.Errorf("mode = %q, want %q", got.Mode, tc.wantMode)
			}
			if len(got.Groups) != len(tc.wantGroups) || (len(got.Groups) > 0 && got.Groups[0] != tc.wantGroups[0]) {
				t.Errorf("groups = %v, want %v", got.Groups, tc.wantGroups)
			}
		})
	}
}
