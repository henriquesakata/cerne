package lint

import (
	"testing"
)

// F-0791 crit. 8: an id of the project a note came from is no citation to
// check, in the base, in a project linking it and in a note with no origin field.
func TestOriginIDsAreNotChecked(t *testing.T) {
	text := "origin:N-0006, [[origin:F-0009]], origin:outra:N-0001, plat:origin:N-0006, [[plat:origin:outra:N-0001]], origin:origin:N-0006 and plat:origin:origin:N-0006\n"
	if got := baseRefs(t, text); len(got) != 0 {
		t.Errorf("got %v", details(got))
	}
	if got := baseRefs(t, "origin:N-0006 and plat:N-9003\n"); len(got) != 1 {
		t.Errorf("got %v", details(got))
	}
}
