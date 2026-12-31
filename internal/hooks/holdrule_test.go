package hooks

import (
	"os"
	"strings"
	"testing"
)

// F-0810 crit. 14: the texts an agent reads when it registers a card say when
// to mark it on hold: only when the person asked for later.
func TestTextsSayWhenToHold(t *testing.T) {
	texts := map[string]string{"rules": SessionRules(true, "", false)}
	for _, f := range []string{"assets/cerne-register-reminder.sh", "../../skills/cerne-authoring/SKILL.md", "../../skills/cerne-authoring/reference/lifecycle.md"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts[f] = string(raw)
	}
	for name, text := range texts {
		if !strings.Contains(text, "`--hold` only if asked for later or the Backlog") {
			t.Errorf("%s does not say when to hold a card", name)
		}
	}
}

// F-0811 crit. 3, 15: the texts that teach an agent --hold ask for the reason,
// the person's, never one made up.
func TestTextsAskForTheHoldReason(t *testing.T) {
	texts := map[string]string{"rules": SessionRules(true, "", false)}
	for _, f := range []string{"assets/cerne-register-reminder.sh", "../../skills/cerne-authoring/reference/lifecycle.md"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts[f] = string(raw)
	}
	for name, text := range texts {
		if !strings.Contains(text, "`--reason` the person's") {
			t.Errorf("%s does not ask for the reason", name)
		}
	}
}
