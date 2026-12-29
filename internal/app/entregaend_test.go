package app

import (
	"strings"
	"testing"
)

// F-0770 crit. 5: the delivery block ends at its last link line, so what a
// person writes after it survives the next stamp.
func TestStampDeliveryKeepsTextAfterTheBlock(t *testing.T) {
	commits, prs := []string{"https://x.test/o/r/commit/abc"}, []string{"https://x.test/o/r/pull/1"}
	stamped := StampDelivery("# R\n\nText.\n", commits, prs)
	if again := StampDelivery(stamped, commits, prs); again != stamped {
		t.Fatalf("a repeat changed a result that ends with the block:\n%q", again)
	}
	for _, after := range []string{"\nAdded by hand.\n", "\n### follow-up\n\n- PR: ask for review\n", "\n## Depois\n\nx\n"} {
		in := stamped + after
		if out := StampDelivery(in, commits, prs); out != in {
			t.Errorf("after %q: got\n%q\nwant\n%q", after, out, in)
		}
	}
	more := StampDelivery(stamped+"\nAdded.\n", append(commits, "https://x.test/o/r/commit/def"), prs)
	if !strings.Contains(more, "Added.") || !strings.Contains(more, "commit/def") {
		t.Errorf("new link or added text lost:\n%q", more)
	}
}
