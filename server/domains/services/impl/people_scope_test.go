package impl

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

func TestCleanPeopleScope(t *testing.T) {
	t.Parallel()
	a, b := uuid.MustParse("00000000-0000-0000-0000-00000000000a"), uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	tests := []struct {
		name    string
		in      entities.PeopleScope
		want    entities.PeopleScope
		refused bool
	}{
		{name: "everyone with nothing named", in: entities.PeopleScope{Mode: "everyone"},
			want: entities.PeopleScope{Mode: "everyone", Groups: []uuid.UUID{}, People: []uuid.UUID{}}},
		{name: "repeats dropped and sorted", in: entities.PeopleScope{Mode: "picked", People: []uuid.UUID{b, a, b}},
			want: entities.PeopleScope{Mode: "picked", Groups: []uuid.UUID{}, People: []uuid.UUID{a, b}}},
		{name: "unknown mode", in: entities.PeopleScope{Mode: "all"}, refused: true},
		{name: "empty mode", in: entities.PeopleScope{}, refused: true},
		{name: "a nil person", in: entities.PeopleScope{Mode: "picked", People: []uuid.UUID{uuid.Nil}}, refused: true},
		{name: "too many groups", in: entities.PeopleScope{Mode: "groups", Groups: manyIDs(maxScopeGroups + 1)}, refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := cleanPeopleScope(tt.in)
			if tt.refused {
				if err == nil {
					t.Fatalf("cleanPeopleScope(%+v) was accepted", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("cleanPeopleScope(%+v): %v", tt.in, err)
			}
			if got.Mode != tt.want.Mode || !slices.Equal(got.Groups, tt.want.Groups) || !slices.Equal(got.People, tt.want.People) {
				t.Fatalf("cleanPeopleScope(%+v) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func manyIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, 0, n)
	for range n {
		ids = append(ids, uuid.New())
	}
	return ids
}
