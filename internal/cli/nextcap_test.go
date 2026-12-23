package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/lint"
)

func manyFindings(rule string, n int) []lint.Finding {
	var fs []lint.Finding
	for i := 1; i <= n; i++ {
		fs = append(fs, lint.Finding{Rule: rule, File: fmt.Sprintf("n%02d.md", i), Detail: "d"})
	}
	return fs
}

// F-0514 crit. 3, 4: through the command, with real findings (untagged-live,
// one per untagged candidate). F-0726 replaced the cap of 5 per rule with 3
// findings in all; --all and --json still carry every one.
func TestNextCapsDebtsAndAllFlag(t *testing.T) {
	projDir, _, _ := setupProject(t)
	for i := 0; i < 7; i++ {
		mustExec(t, projDir, "feature", "new", fmt.Sprintf("Cartao numero %c", 'a'+i), "--context", "why")
	}
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if strings.Count(out[strings.Index(out, "DEBTS"):], " → ") != 3 || !strings.Contains(out, " yours, 0 for the person") {
		t.Fatalf("default next not capped:\n%s", out)
	}
	out, err = execCerne(t, "next", "--all", "--dir", projDir)
	if err != nil || !strings.Contains(out, "UNTAGGED-LIVE (7)") || strings.Contains(out, "yours, ") {
		t.Fatalf("next --all truncated (%v):\n%s", err, out)
	}
	out, err = execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v", err)
	}
	var q struct {
		Debts []struct {
			Rule string `json:"rule"`
		} `json:"debts"`
	}
	if err := json.Unmarshal([]byte(out), &q); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	n := 0
	for _, d := range q.Debts {
		if d.Rule == lint.RuleUntaggedLive {
			n++
		}
	}
	if n != 7 {
		t.Fatalf("json debts untagged-live = %d, want 7 (never truncated)", n)
	}
}
