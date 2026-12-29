package hooks

import (
	"strings"
	"testing"
)

// F-0789 crit. 10: the gate rule read at session start names the exception.
func TestSessionRulesNameTheBugException(t *testing.T) {
	for name, text := range map[string]string{"RegisterRules": RegisterRules, "session": SessionRules(false, "", false)} {
		if !strings.Contains(text, "cerne bug verify") {
			t.Errorf("%s does not name the bug check", name)
		}
	}
}
