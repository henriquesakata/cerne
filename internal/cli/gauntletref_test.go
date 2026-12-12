package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gauntlet"
)

// refFixture is gauntletFixture with the checkout moved back to main: the
// feature branch exists but is not checked out.
func gauntletRefFixture(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, repoDir = gauntletFixture(t)
	gitIn(t, projDir, "checkout", "-q", "main")
	return projDir, repoDir
}

func TestGauntletArtifactRef(t *testing.T) { // F-0592 crit. 1
	projDir, _ := gauntletRefFixture(t)
	dest := filepath.Join(t.TempDir(), "ref.txt")
	_, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--ref", "feature/x", "--out", dest, "--dir", projDir)
	if err != nil {
		t.Fatalf("artifact --ref: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "diff main..feature/x,") {
		t.Errorf("stderr does not name the mode: %s", stderr)
	}
	byRef, _ := os.ReadFile(dest)
	if !strings.Contains(string(byRef), "code.go") {
		t.Fatalf("the ref's diff is missing:\n%s", byRef)
	}
	gitIn(t, projDir, "checkout", "-q", "feature/x")
	dest2 := filepath.Join(t.TempDir(), "here.txt")
	if _, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--out", dest2, "--dir", projDir); err != nil {
		t.Fatalf("artifact: %v\n%s", err, stderr)
	}
	here, _ := os.ReadFile(dest2)
	if string(here) != string(byRef) {
		t.Errorf("the bundle differs from the one built on the checkout:\n%s\n---\n%s", byRef, here)
	}
}

func TestGauntletArtifactRefRefusals(t *testing.T) { // F-0592 crit. 2, 3
	projDir, repoDir := gauntletRefFixture(t)
	head := gitIn(t, repoDir, "rev-parse", "HEAD")
	dest := filepath.Join(t.TempDir(), "a.txt")
	out, err := execCerne(t, "gauntlet", "artifact", "F-0001", "--ref", "nope", "--out", dest, "--dir", projDir)
	if !errors.Is(err, gauntlet.ErrBadRef) || !strings.Contains(err.Error(), "ref not found: nope") {
		t.Errorf("bad ref: err=%v out=%s", err, out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("the bundle was written despite the bad ref")
	}
	if got := gitIn(t, repoDir, "rev-parse", "HEAD"); got != head {
		t.Error("the backend moved")
	}
	_, err = execCerne(t, "gauntlet", "artifact", "F-0001", "--ref", "feature/x", "--commits", "--dir", projDir)
	if err == nil || err.Error() != "--ref and --commits do not combine: --commits reads the commits on the base" {
		t.Errorf("--ref --commits: %v", err)
	}
}

func TestGauntletArtifactWarnsWhenNoCommitCitesTheID(t *testing.T) { // F-0592 crit. 4
	projDir, _ := gauntletRefFixture(t)
	gitIn(t, projDir, "checkout", "-q", "-b", "feature/y")
	if err := os.WriteFile(filepath.Join(projDir, "other.go"), []byte("package y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, projDir, "add", "other.go")
	gitIn(t, projDir, "commit", "-q", "-m", "feat: another card (F-0002)")
	gitIn(t, projDir, "checkout", "-q", "main")
	const warn = "warning: no commit from main to feature/y cites F-0001: this checkout may not be its delivery; pass --ref <branch>"
	_, stderr, err := execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--ref", "feature/y", "--out", filepath.Join(t.TempDir(), "a"), "--dir", projDir)
	if err != nil || !strings.Contains(stderr, warn) {
		t.Fatalf("want the warning: err=%v stderr=%s", err, stderr)
	}
	// the delivery cites F-0001: silent
	gitIn(t, projDir, "checkout", "-q", "feature/x")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "feat: alpha (F-0001)")
	gitIn(t, projDir, "checkout", "-q", "main")
	_, stderr, err = execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--ref", "feature/x", "--out", filepath.Join(t.TempDir(), "b"), "--dir", projDir)
	if err != nil || strings.Contains(stderr, "warning") {
		t.Errorf("a cited commit must not warn: err=%v stderr=%s", err, stderr)
	}
	// the checkout on main with HEAD diff empty keeps only today's warning
	_, stderr, _ = execCerneSplit(t, "gauntlet", "artifact", "F-0001", "--out", filepath.Join(t.TempDir(), "c"), "--dir", projDir)
	if !strings.Contains(stderr, "warning: empty diff") || strings.Contains(stderr, "cites F-0001") {
		t.Errorf("empty diff: %s", stderr)
	}
}
