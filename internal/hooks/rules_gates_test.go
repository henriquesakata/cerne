package hooks

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// B-0190: the human gates reach the agent even when only the first 2 KB of the
// session start do.
func TestHumanGatesOpenTheRules(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "1") // the longest gate item
	for _, l := range append(doclang.Langs(), "") {
		rules := SessionRules(true, l, false)
		from := strings.Index(rules, "- HUMAN GATES")
		if from < 0 || from+strings.Index(rules[from:], "\n") > 2048 {
			t.Errorf("%q: the HUMAN GATES item does not end within the first 2048 bytes (starts at %d)", l, from)
		}
	}
}
