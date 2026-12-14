package peoplemerge

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

func TestFind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		records   []Record
		want      [][]uuid.UUID
		reasons   []string
		conflicts [][]string
	}{
		{
			name:    "nobody shares anything",
			records: []Record{{ID: id(1), Username: "ada"}, {ID: id(2), Username: "bo"}},
		},
		{
			name: "the same username in two projects, any case",
			records: []Record{
				{ID: id(2), Username: "Ada", Email: "ada@example.com"},
				{ID: id(1), Username: "ada", Email: "ADA@example.com"},
			},
			want: [][]uuid.UUID{{id(1), id(2)}}, reasons: []string{ByUsername}, conflicts: [][]string{{"username"}},
		},
		{
			name: "an external id beats an email, and joins across",
			records: []Record{
				{ID: id(1), Username: "ada", ExternalID: "E1", Email: "a@x"},
				{ID: id(2), Username: "ada.l", ExternalID: "E1"},
				{ID: id(3), Username: "lovelace", Email: "A@X"},
			},
			want: [][]uuid.UUID{{id(1), id(2), id(3)}}, reasons: []string{ByExternalID}, conflicts: [][]string{{"username"}},
		},
		{
			name: "empty keys join nobody",
			records: []Record{
				{ID: id(1), Username: "ada"}, {ID: id(2), Username: "bo"},
			},
		},
		{
			name: "field values that differ are listed, missing ones are not",
			records: []Record{
				{ID: id(1), Username: "ada", Fields: map[string]string{"grade": "7", "city": "Oslo"}},
				{ID: id(2), Username: "ada", Fields: map[string]string{"grade": "8"}},
			},
			want: [][]uuid.UUID{{id(1), id(2)}}, reasons: []string{ByUsername}, conflicts: [][]string{{"field:grade"}},
		},
		{
			name: "the bigger group first",
			records: []Record{
				{ID: id(1), Username: "zed"}, {ID: id(2), Username: "zed"}, {ID: id(3), Username: "zed"},
				{ID: id(4), Username: "ada"}, {ID: id(5), Username: "ada"},
			},
			want:    [][]uuid.UUID{{id(1), id(2), id(3)}, {id(4), id(5)}},
			reasons: []string{ByUsername, ByUsername}, conflicts: [][]string{nil, nil},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Find(tt.records)
			if len(got) != len(tt.want) {
				t.Fatalf("Find = %d groups %+v, want %d", len(got), got, len(tt.want))
			}
			for i, g := range got {
				if !slices.Equal(g.IDs(), tt.want[i]) {
					t.Errorf("group %d = %v, want %v", i, g.IDs(), tt.want[i])
				}
				if g.Reason != tt.reasons[i] {
					t.Errorf("group %d reason = %q, want %q", i, g.Reason, tt.reasons[i])
				}
				if !slices.Equal(g.Conflicts, tt.conflicts[i]) {
					t.Errorf("group %d conflicts = %v, want %v", i, g.Conflicts, tt.conflicts[i])
				}
			}
		})
	}
}
