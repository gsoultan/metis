package impl

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/internal/pkg/apierr"
	"github.com/gsoultan/metis/server/domains/entities"
)

func TestAMergeNamesWhoToKeepAndWhoToFoldIn(t *testing.T) {
	keep, a, b := uuid.New(), uuid.New(), uuid.New()
	cleaned, err := cleanPeopleMerge(entities.PeopleMerge{Keep: keep, Merge: []uuid.UUID{a, b, a}})
	if err != nil || len(cleaned.Merge) != 2 {
		t.Fatalf("cleaned = %+v, %v; want a and b once each", cleaned, err)
	}
	many := make([]uuid.UUID, entities.MaxPeopleMerged+1)
	for i := range many {
		many[i] = uuid.New()
	}
	for name, merge := range map[string]entities.PeopleMerge{
		"nobody kept":       {Merge: []uuid.UUID{a}},
		"nobody merged":     {Keep: keep},
		"kept among merged": {Keep: keep, Merge: []uuid.UUID{keep}},
		"an empty id":       {Keep: keep, Merge: []uuid.UUID{uuid.Nil}},
		"too many at once":  {Keep: keep, Merge: many},
	} {
		if _, err := cleanPeopleMerge(merge); !errors.Is(err, apierr.ErrInvalidArgument) {
			t.Errorf("%s: %v, want invalid", name, err)
		}
	}
}
