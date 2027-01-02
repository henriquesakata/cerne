package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0833 crit. 8, 12: the block of loosened tests in the bundle of the branch,
// of --ref and of --commits, under --exclude and the project's test_patterns,
// in the documents' language, whatever the user's diff config says.
func TestGauntletArtifactLoosened(t *testing.T) {
	projDir, _ := gauntletFixture(t)
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(projDir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, projDir, "checkout", "-q", "main")
	write("a/x_test.go", "package a\n\nfunc TestGone(t *testing.T) {\n\tt.Fatal(1)\n}\n")
	write("y.check.go", "package y\n\nfunc TestMine(t *testing.T) {}\n")
	gitIn(t, projDir, "add", "a", "y.check.go")
	gitIn(t, projDir, "commit", "-q", "-m", "tests")
	gitIn(t, projDir, "checkout", "-q", "-b", "feature/y")
	write("a/x_test.go", "package a\n\nfunc TestGone(t *testing.T) {\n}\n")
	write("y.check.go", "package y\n")
	gitIn(t, projDir, "commit", "-qam", "loosen (F-0001)")
	write("a/x_test.go", "package a\n")
	gitIn(t, projDir, "commit", "-qam", "drop (F-0001)")
	gitIn(t, projDir, "config", "diff.noprefix", "true")

	block := func(args ...string) string {
		t.Helper()
		out, stderr, err := execCerneSplit(t, append([]string{"gauntlet", "artifact", "F-0001", "--dir", projDir}, args...)...)
		if err != nil {
			t.Fatalf("artifact %v: %v\n%s", args, err, stderr)
		}
		_, rest, _ := strings.Cut(out, "=== TESTES AFROUXADOS (início) ===\n")
		got, _, ok := strings.Cut(rest, "=== TESTES AFROUXADOS (fim) ===")
		if !ok {
			t.Fatalf("no block for %v:\n%s", args, out)
		}
		return got
	}
	gone := "- teste que sumiu: `TestGone`, `a/x_test.go`:3"
	checks := "- menos linhas de verificação: `a/x_test.go`:4 (1 removidas, 0 acrescentadas)"
	has := func(got string, want ...string) {
		t.Helper()
		var items []string
		for _, l := range strings.Split(got, "\n") {
			if strings.HasPrefix(l, "- ") {
				items = append(items, l)
			}
		}
		if strings.Join(items, "\n") != strings.Join(want, "\n") {
			t.Errorf("items:\n%q\nwant:\n%q", items, want)
		}
	}
	has(block(), gone, checks)
	// --ref reads the branch from another checkout.
	gitIn(t, projDir, "checkout", "-q", "main")
	has(block("--ref", "feature/y"), gone, checks)
	// --commits sums every commit of the card: the check goes in the first.
	gitIn(t, projDir, "merge", "-q", "--no-ff", "-m", "merge", "feature/y")
	has(block("--commits"), checks, gone)
	gitIn(t, projDir, "reset", "-q", "--hard", "HEAD~1")
	has(block("--ref", "feature/y", "--exclude", "a/"))
	// The project's test_patterns say which files are tests.
	cfg := filepath.Join(projDir, ".cernerc")
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(cfg, append([]byte("test_patterns = [\"*.check.go\"]\n"), data...), 0o644)
	has(block("--ref", "feature/y"), "- teste que sumiu: `TestMine`, `y.check.go`:3")
}
