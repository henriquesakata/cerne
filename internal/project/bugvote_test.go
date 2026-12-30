package project

import (
	"strings"
	"testing"
)

// F-0802 crit. 9: the Settings screen tells the second vote and what it spends.
func TestBugCheckDescriptionTellsTheSecondVote(t *testing.T) {
	d := declared("gates.bug_check").Description
	for _, want := range []string{"not-a-bug asks for one more check", "tokens", "a person"} {
		if !strings.Contains(d, want) {
			t.Errorf("description lacks %q: %s", want, d)
		}
	}
}
