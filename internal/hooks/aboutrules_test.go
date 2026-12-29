package hooks

import (
	"os"
	"strings"
	"testing"
)

// F-0774 crit. 7: the session-start rules teach to ask the base, with 2 to 4
// short questions, before the spec is written.
func TestRulesTeachContextAboutBeforeTheSpec(t *testing.T) {
	script, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	const want = "Before writing that spec, ask what the base knows"
	for name, text := range map[string]string{"registerHead": registerHead, "script": string(script)} {
		if !strings.Contains(text, want) || !strings.Contains(text, `cerne context --about "<question>"`) || !strings.Contains(text, "2 to 4 short questions") {
			t.Errorf("%s does not teach it", name)
		}
	}
}
