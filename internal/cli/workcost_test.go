package cli

import (
	"strings"
	"testing"
)

// F-0614 crit. 3: work done and work abandon say what they recorded.
func TestWorkCloseSaysWhatCostItRecorded(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	projDir, _, _ := setupProject(t)
	for _, args := range [][]string{{"done"}, {"abandon", "--reason", "not needed"}} {
		out := mustCerne(t, "work", "start", "Pesquisar alternativas", "--dir", projDir)
		id := strings.Fields(out)[0]
		id = strings.TrimSuffix(id, ":")
		closeOut := mustCerne(t, append(append([]string{"work", args[0], id}, args[1:]...), "--dir", projDir)...)
		if !strings.Contains(closeOut, "cost not measured: ") {
			t.Fatalf("work %s printed no cost line:\n%s", args[0], closeOut)
		}
	}
}
