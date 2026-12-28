package cli

import (
	"slices"
	"testing"
)

// F-0766 crit. 1: the commit guard does not block on a base's card.
func TestGuardIgnoresBaseIDs(t *testing.T) {
	if got := guardCitedIDs("fix: as plat:F-0001 asks (F-0002)", "main"); !slices.Equal(got, []string{"F-0002"}) {
		t.Errorf("guardCitedIDs = %v", got)
	}
}
