package personfields

import (
	"testing"

	"github.com/gsoultan/metis/server/domains/entities"
)

func TestANegativePositionIsRefused(t *testing.T) {
	_, err := Normalize(entities.PersonField{Key: "department", Label: "Department", Kind: entities.PersonFieldText, Position: -1})
	if err == nil {
		t.Fatal("a negative position is refused")
	}
}
