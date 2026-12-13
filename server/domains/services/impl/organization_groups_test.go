package impl

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func TestCleanGroupChange(t *testing.T) {
	t.Parallel()
	ptr := func(s string) *string { return &s }
	parent := uuid.New()
	nilID := uuid.Nil
	tests := []struct {
		name     string
		in       entities.GroupChange
		wantKind string
		refused  bool
	}{
		{name: "kind trimmed", in: entities.GroupChange{Kind: ptr("  Department ")}, wantKind: "Department"},
		{name: "kind cleared", in: entities.GroupChange{Kind: ptr("")}, wantKind: ""},
		{name: "a move", in: entities.GroupChange{Parent: &parent}},
		{name: "to the top", in: entities.GroupChange{ToTop: true}},
		{name: "nothing asked", in: entities.GroupChange{}, refused: true},
		{name: "two places", in: entities.GroupChange{Parent: &parent, ToTop: true}, refused: true},
		{name: "a parent with no id", in: entities.GroupChange{Parent: &nilID}, refused: true},
		{name: "kind too long", in: entities.GroupChange{Kind: ptr(strings.Repeat("k", entities.MaxGroupKindLength+1))}, refused: true},
		{name: "kind with a newline", in: entities.GroupChange{Kind: ptr("Team\nB")}, refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := cleanGroupChange(tt.in)
			if tt.refused {
				if err == nil {
					t.Fatalf("cleanGroupChange(%+v) was accepted", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("cleanGroupChange(%+v): %v", tt.in, err)
			}
			if tt.in.Kind != nil && *got.Kind != tt.wantKind {
				t.Fatalf("kind = %q, want %q", *got.Kind, tt.wantKind)
			}
		})
	}
}
