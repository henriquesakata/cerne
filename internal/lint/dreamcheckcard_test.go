package lint

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0736 crit. 5: what an example holds is never read as a criterion of the
// card, numbered line or heading.
func TestSpecCriteria_OfTheCardOfACheck(t *testing.T) {
	for _, l := range doclang.Langs() {
		card := doclang.DreamCheckCard(l, doclang.DreamCheck{Note: "N-0001", Quote: "q", Rule: "r", How: "test", Where: "cmd", Message: "m",
			Passes: "4. ship", Fails: "## Title\n5. stop"})
		if got := specCriteria([]byte(card)); !slices.Equal(got, []int{1, 2, 3, 4}) {
			t.Errorf("%s: criteria = %v:\n%s", l, got, card)
		}
	}
}
