package hooks

import (
	"os"
	"strings"
	"testing"
)

// F-0770 crit. 7: the session-start rules teach --file as the way to close.
func TestRulesTeachCompleteWithFile(t *testing.T) {
	script, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"registerHead": registerHead, "script": string(script)} {
		for _, want := range []string{"cerne feature complete <id> --file <result.md>", "cerne feature complete B-NNNN --file <result.md>"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}
