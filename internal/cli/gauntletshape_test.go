package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0773 crit. 1, 4: the table reads the same ends as the diff, in the three
// ways the bundle is built.
func TestGauntletArtifactFileTable(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	commit := func(line string, n int, msg string) {
		os.WriteFile(filepath.Join(projDir, "twice.go"), []byte(strings.Repeat(line+"\n", n)), 0o644)
		gitIn(t, projDir, "add", "twice.go")
		gitIn(t, projDir, "commit", "-q", "-m", msg)
	}
	commit("x", 2, "feat: one (F-0001)")
	commit("y", 5, "feat: two (F-0001)")
	table := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append([]string{"gauntlet", "artifact", "F-0001", "--dir", projDir}, args...)...)
		if err != nil {
			t.Fatalf("artifact %v: %v\n%s", args, err, out)
		}
		_, rest, _ := strings.Cut(out, "=== TAMANHO DOS ARQUIVOS (início) ===")
		body, _, _ := strings.Cut(rest, "=== TAMANHO DOS ARQUIVOS (fim) ===")
		return body
	}
	both := "| 0 | 5 | 5 | twice.go |\n| 0 | 1 | 1 | code.go |\n"
	if got := table(); !strings.Contains(got, both) {
		t.Errorf("branch diff table:\n%s", got)
	}
	if got := table("--exclude", "code.go"); !strings.Contains(got, "twice.go") || strings.Contains(got, "code.go") {
		t.Errorf("--exclude table:\n%s", got)
	}
	gitIn(t, projDir, "checkout", "-q", "main")
	if got := table("--ref", "feature/x"); !strings.Contains(got, both) {
		t.Errorf("--ref table:\n%s", got)
	}
	gitIn(t, projDir, "merge", "-q", "--no-ff", "-m", "merge", "feature/x")
	if got := table("--commits"); !strings.Contains(got, "| 0 | 5 | 7 | twice.go |\n") || strings.Contains(got, "code.go") {
		t.Errorf("--commits table:\n%s", got)
	}
}
