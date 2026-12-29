package app

import (
	"errors"
	"testing"
)

// F-0775 crit. 1: accepting a dream proposal does not replace a list of
// problems by the sentence about one of them.
func TestDreamAcceptKeepsRefusalList(t *testing.T) {
	list := Refused([]error{errors.New("--module is required"), &SimilarExistsError{Live: []SimilarMatch{{ID: "F-0001"}}}})
	if got := dreamAcceptError(list, "1", "note"); got.Error() != list.Error() {
		t.Fatalf("got %q, want the list", got)
	}
}
