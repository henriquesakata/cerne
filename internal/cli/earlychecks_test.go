package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/lint"
)

// The five rules that fail before the push (F-0818): each check in a file of
// its own, with a mark without "(ci)" and a message that names the note
// (F-0818 crit. 8), while the workflows that refuse the same on the PR stay and
// the CI runs the tests of the two scripts (F-0818 crit. 7).
func TestEveryEarlyCheckIsAloneInItsFile(t *testing.T) {
	read := func(file string) string {
		t.Helper()
		b, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for file, want := range map[string]struct {
		id string
		ci bool
	}{
		"scripts/check-ui-dist.sh":            {"N-0291", false},
		"scripts/check-secrets.sh":            {"N-0298", false},
		"internal/mcp/manifest_test.go":       {"N-0318", false},
		"internal/cli/agentlist_test.go":      {"N-0319", false},
		"internal/cli/quotedcommands_test.go": {"N-0269", false},
		".github/workflows/ui-dist-drift.yml": {"N-0291", true},
		".github/workflows/gitleaks.yml":      {"N-0298", true},
	} {
		text := read(file)
		marks := lint.ParseEnforceMarks(file, text)
		if len(marks) != 1 || marks[0].ID != want.id || marks[0].CI != want.ci || !strings.Contains(text, "cerne show "+want.id) {
			t.Errorf("%s: marks %+v; want one of %s (ci: %v) and a message that says 'cerne show %s'; why: cerne show %s", file, marks, want.id, want.ci, want.id, want.id)
		}
	}
	// every failure of the agent list that is not a broken setup says the fix
	// and the note (F-0818 crit. 8).
	if n := strings.Count(read("internal/cli/agentlist_test.go"), "why: cerne show N-0319"); n != 4 {
		t.Errorf("internal/cli/agentlist_test.go: %d failures say the fix and cite the note, want the 4 of the check; why: cerne show N-0319", n)
	}
	ci := read(".github/workflows/ci.yml")
	for _, script := range []string{"scripts/check-ui-dist_test.sh", "scripts/check-secrets_test.sh"} {
		if !strings.Contains(ci, "sh "+script) {
			t.Errorf("the CI does not run %s", script)
		}
	}
}
