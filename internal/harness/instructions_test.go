package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeAt(t *testing.T, dir, rel, text string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func instrPaths(files []lint.InstructionFile) []string {
	var p []string
	for _, f := range files {
		p = append(p, f.Path)
	}
	slices.Sort(p)
	return p
}

// F-0539 crit. 1, 4
func TestProjectInstructionFilesInGit(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	for _, rel := range []string{"AGENTS.md", "CLAUDE.md", "docs/x/CLAUDE.md", "testdata/AGENTS.md", "vendor/a/CLAUDE.md", "node_modules/p/GEMINI.md", "fixtures/CLAUDE.md", ".github/copilot-instructions.md", "README.md"} {
		writeAt(t, dir, rel, "rules of "+rel+"\n"+strings.Repeat("rule\n", 7))
	}
	writeAt(t, dir, "GEMINI.md", "untracked\n")
	gitIn(t, dir, "add", "AGENTS.md", "CLAUDE.md", "docs", "testdata", "vendor", "node_modules", "fixtures", ".github", "README.md")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	for i := 0; i < 6; i++ {
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "later")
	}

	files, err := ProjectInstructionFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".github/copilot-instructions.md", "AGENTS.md", "CLAUDE.md", "docs/x/CLAUDE.md"}
	if got := instrPaths(files); !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for _, f := range files {
		if f.Path == "AGENTS.md" && (!f.HasHistory || f.CommitsSince != 6 || f.LastEdit.IsZero() || !strings.HasPrefix(f.Text, "rules of AGENTS.md")) {
			t.Errorf("AGENTS.md = %+v", f)
		}
	}
}

// F-0539 crit. 1: a symlink is listed as such and not read.
func TestProjectInstructionFilesSymlink(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	writeAt(t, dir, "AGENTS.md", "x\n")
	if err := os.Symlink("AGENTS.md", filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Skip("symlinks unavailable")
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	files, err := ProjectInstructionFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == "CLAUDE.md" && (!f.Symlink || f.Text != "") {
			t.Errorf("CLAUDE.md = %+v", f)
		}
	}
}

// F-0539 crit. 5
func TestProjectInstructionFilesWithoutGit(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"AGENTS.md", "sub/CLAUDE.md", "testdata/AGENTS.md", "vendor/CLAUDE.md", ".git/GEMINI.md", "README.md"} {
		writeAt(t, dir, rel, "x\n")
	}
	files, err := ProjectInstructionFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := instrPaths(files), []string{"AGENTS.md", "sub/CLAUDE.md"}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for _, f := range files {
		if f.HasHistory {
			t.Errorf("%s must have no history outside git", f.Path)
		}
	}
}

// F-0539 crit. 3: a path ignored by git counts as present.
func TestProjectPathExists(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	writeAt(t, dir, ".gitignore", ".docs/\nCLAUDE.local.md\n")
	writeAt(t, dir, "real.md", "x\n")
	if !ProjectPathOnDisk(dir)("real.md") || ProjectPathOnDisk(dir)("gone.md") {
		t.Error("ProjectPathOnDisk is wrong")
	}
	ign := ProjectPathsIgnored(dir)([]string{"real.md", ".docs/CONTEXT.md", "CLAUDE.local.md", "gone.md"})
	for rel, want := range map[string]bool{"real.md": false, ".docs/CONTEXT.md": true, "CLAUDE.local.md": true, "gone.md": false} {
		if ign[rel] != want {
			t.Errorf("ignored(%q) = %v, want %v", rel, ign[rel], want)
		}
	}
	if len(ProjectPathsIgnored(t.TempDir())([]string{"gone.md"})) != 0 {
		t.Error("outside git nothing is ignored")
	}
}

// F-0539 crit. 3: a path git cannot check (under a symlinked folder) aborts the
// batch with exit 128; the paths after it must still be answered, and the
// uncheckable one counts as ignored (fail-open).
func TestProjectPathsIgnoredSurvivesAnUncheckablePath(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	writeAt(t, dir, ".gitignore", ".docs/\n")
	writeAt(t, dir, "real/x.md", "x\n")
	if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	// B-0119: a loaded machine makes every git call slow; the budget is the
	// other test's subject, so this one must not race the wall clock.
	origRun, origBudget := instrGitRun, instrFallbackBudget
	defer func() { instrGitRun, instrFallbackBudget = origRun, origBudget }()
	instrFallbackBudget = time.Hour // pinned: no load can spend it
	instrGitRun = func(d, stdin string, args ...string) ([]byte, error) {
		time.Sleep(15 * time.Millisecond)
		return origRun(d, stdin, args...)
	}
	ign := ProjectPathsIgnored(dir)([]string{"link/x.md", ".docs/CONTEXT.md", "gone.md", "../out.md"})
	if !ign[".docs/CONTEXT.md"] {
		t.Errorf(".docs/CONTEXT.md lost after the failing path: %v", ign)
	}
	if !ign["link/x.md"] {
		t.Errorf("an uncheckable path must count as ignored: %v", ign)
	}
	if ign["gone.md"] || ign["../out.md"] {
		t.Errorf("unexpected ignored: %v", ign)
	}
}

// F-0539 crit. 3: the per-path fallback has one overall budget; once spent, the
// remaining paths count as ignored without another git call.
func TestProjectPathsIgnoredFallbackStopsWhenTheBudgetIsSpent(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	writeAt(t, dir, "real/x.md", "x\n")
	if err := os.Symlink("real", filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	origRun, origBudget := instrGitRun, instrFallbackBudget
	defer func() { instrGitRun, instrFallbackBudget = origRun, origBudget }()
	instrFallbackBudget = 0
	perPath := 0
	instrGitRun = func(d, stdin string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "-q" {
			perPath++
		}
		return origRun(d, stdin, args...)
	}
	ign := ProjectPathsIgnored(dir)([]string{"link/x.md", "a.md", "b.md"})
	if perPath != 0 || !ign["a.md"] || !ign["b.md"] || !ign["link/x.md"] {
		t.Errorf("per-path calls = %d, ignored = %v", perPath, ign)
	}
}

// F-0539 crit. 4: the history calls run only with two root files that have
// content of their own (no wall-clock assertion: the calls are counted).
func TestProjectInstructionFilesHistoryOnlyWithTwoRootFiles(t *testing.T) {
	own := "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
	count := func(dir string) (history int) {
		orig := instrGitRun
		defer func() { instrGitRun = orig }()
		instrGitRun = func(d, stdin string, args ...string) ([]byte, error) {
			if args[0] == "log" || args[0] == "rev-list" {
				history++
			}
			return orig(d, stdin, args...)
		}
		if _, err := ProjectInstructionFiles(dir); err != nil {
			t.Fatal(err)
		}
		return history
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	writeAt(t, dir, "AGENTS.md", own)
	writeAt(t, dir, "CLAUDE.md", "@AGENTS.md\n") // a pointer: no content of its own
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	if n := count(dir); n != 0 {
		t.Errorf("one root file with content: %d history calls, want 0", n)
	}
	writeAt(t, dir, "GEMINI.md", own)
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "second")
	if n := count(dir); n != 4 { // log + rev-list for each of the two
		t.Errorf("two root files with content: %d history calls, want 4", n)
	}
}
