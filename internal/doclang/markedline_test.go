package doclang

import (
	"slices"
	"testing"
)

// F-0795 crit. 7, 8
func TestMarkedTestLineIsReadBackAsItsCitation(t *testing.T) {
	for _, l := range []Lang{PT, EN} {
		for _, nums := range [][]int{{4}, {1, 2}, {1, 3, 5}} {
			line := MarkedTestLine(nums, l)
			cs := Citations(line)
			if !IsMarkedTestLine(line) || len(cs) != 1 || !slices.Equal(cs[0].Numbers, nums) || cs[0].Plural != (len(nums) > 1) {
				t.Errorf("%s %q: %+v", l, line, cs)
			}
		}
	}
	for _, prose := range []string{"critério 1: conferido à mão.", "Critérios 1, 2: conferidos.", ""} {
		if IsMarkedTestLine(prose) {
			t.Errorf("%q is the author's line", prose)
		}
	}
}
