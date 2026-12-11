package common

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/gsoultan/metis/internal/pkg/apierr"
)

// A save made from a copy somebody else has since replaced is answered 409, so
// a client can tell "read again" from "you sent something wrong".
func TestAConflictIsA409(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("saving the draft: %w", apierr.Conflictf("saved by somebody else"))
	if got := CodeFrom(err); got != http.StatusConflict {
		t.Fatalf("CodeFrom = %d, want %d", got, http.StatusConflict)
	}
}
