package hooks

import (
	"strings"
	"testing"
)

// F-0779 crit. 11
func TestSessionRulesSayWhatTheLightLevelChanges(t *testing.T) {
	const want = "A light feature needs no plan"
	for name, rules := range map[string]string{"register": RegisterRules, "session": SessionRules(true, "", false)} {
		if !strings.Contains(rules, want) || !strings.Contains(rules, "born with Result and Acceptance only") {
			t.Errorf("%s rules missing what the light level changes", name)
		}
	}
}
