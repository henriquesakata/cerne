package index

import (
	"slices"
	"testing"
)

// F-0750 crit. 4: an entry that covers most of the query keeps a place in the
// group, even behind entries that hold more of its words, so the group is never
// called weak for having cut it.
func TestCoveringEntryKeepsAPlaceInTheGroup(t *testing.T) {
	var bodies []string
	for range 14 {
		bodies = append(bodies, "alfa beta")
	}
	bodies = append(bodies, "gama")
	for range 15 {
		bodies = append(bodies, "outra coisa")
	}
	group, err := SearchCurrent(seedNotes(t, bodies...), "alfa beta gama", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(group) != 5 || !slices.Contains(entityIDs(group), "N-0015") || !CoversQuery(group) {
		t.Errorf("group = %v, covers %v; want 5 with N-0015", entityIDs(group), CoversQuery(group))
	}
}
