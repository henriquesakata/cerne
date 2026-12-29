package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// deadTriggers runs ProjectLint over a backend holding one active note with the
// triggers, for the project at projDir, and returns the dead ones named.
func deadTriggers(t *testing.T, projDir string, when ...string) []string {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	repoDir := t.TempDir()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "N-0001", State: domain.NoteActive, When: when, CreatedAt: lintNow()}); err != nil {
		t.Fatal(err)
	}
	findings, err := ProjectLint(repoDir, projDir, project.Config{ProjectID: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var dead []string
	for _, f := range findings {
		if f.Rule == lint.RuleDeadTrigger {
			for _, w := range when {
				if strings.Contains(f.Detail, "'"+w+"' matches") {
					dead = append(dead, w)
				}
			}
		}
	}
	return dead
}

func repoWith(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// F-0727 crit. 1, 2: the files of the project decide; a file not added yet keeps
// its trigger alive, because the edit hook fires on it.
func TestProjectLintDeadTrigger(t *testing.T) {
	dir := repoWith(t, "src/a.go")
	if err := os.WriteFile(filepath.Join(dir, "src", "untracked.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := deadTriggers(t, dir, "edit:src/a.go", "edit:src/untracked.go", "edit:old/**")
	if want := []string{"edit:old/**"}; !slices.Equal(got, want) {
		t.Fatalf("dead = %v, want %v", got, want)
	}
}

// F-0727 crit. 1: a project in a subfolder keeps alive the triggers written
// from the repository root and those written from the project folder (the one
// the edit hook matches), and names the rest.
func TestProjectLintDeadTriggerInSubfolder(t *testing.T) {
	top := repoWith(t, "app/.cernerc", "app/src/a.go", "lib/b.go")
	if err := os.WriteFile(filepath.Join(top, "app", ".cernerc"), []byte("project_id = \"p\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// run from below the project folder, as 'cerne lint' may be
	got := deadTriggers(t, filepath.Join(top, "app", "src"), "edit:src/a.go", "edit:app/src/a.go", "edit:lib/**", "edit:gone/**")
	if want := []string{"edit:gone/**"}; !slices.Equal(got, want) {
		t.Fatalf("dead = %v, want %v", got, want)
	}
}

// F-0727 crit. 4: no git, nothing versioned under the project, or git failing:
// nothing is accused.
func TestProjectLintDeadTriggerWithoutGit(t *testing.T) {
	if got := deadTriggers(t, t.TempDir(), "edit:gone.go"); got != nil {
		t.Fatalf("not a git project: %v", got)
	}
	nested := filepath.Join(repoWith(t, "a.go"), "unversioned")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := deadTriggers(t, nested, "edit:gone.go"); got != nil {
		t.Fatalf("a folder with nothing versioned: %v", got)
	}
	old := gitLsFiles
	t.Cleanup(func() { gitLsFiles = old })
	gitLsFiles = func(context.Context, string) ([]byte, error) { return []byte("a.go\x00"), errors.New("boom") }
	if got := deadTriggers(t, repoWith(t, "a.go"), "edit:gone.go"); got != nil {
		t.Fatalf("git failed: %v", got)
	}
}

// F-0727 crit. 5: with no active edit: trigger git is not called at all.
func TestProjectLintDeadTriggerCallsGitOnlyWhenNeeded(t *testing.T) {
	calls := 0
	old := gitLsFiles
	t.Cleanup(func() { gitLsFiles = old })
	gitLsFiles = func(ctx context.Context, top string) ([]byte, error) { calls++; return old(ctx, top) }
	dir := repoWith(t, "a.go")
	deadTriggers(t, dir, "bash:git tag")
	if calls != 0 {
		t.Fatalf("calls = %d with only a bash: trigger, want 0", calls)
	}
	deadTriggers(t, dir, "edit:a.go", "edit:gone.go")
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func gitDo(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "protocol.file.allow=always"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func put(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0727 crit. 1: the edit hook fires on any file on disk, so an ignored file
// or folder, a new file or folder and what a submodule holds are never accused.
func TestProjectLintDeadTriggerSparesWhatTheHookShows(t *testing.T) {
	sub := repoWith(t, "l.go")
	gitDo(t, sub, "commit", "-qm", "sub")
	dir := repoWith(t, "src/a.go")
	gitDo(t, dir, "submodule", "add", "-q", sub, "vendor/lib")
	put(t, dir, "secret.env", "gen/deep/g.go", "src/new.go", "newdir/n.go")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("secret.env\ngen/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := deadTriggers(t, dir,
		"edit:secret.env", "edit:gen/**", "edit:gen/deep/g.go", "edit:src/new.go", "edit:newdir/**", "edit:newdir/n.go",
		"edit:vendor/lib/**", "edit:vendor/lib/l.go", "edit:vendor/**",
		"edit:old/**", "edit:src/gone.go", "edit:ge/**")
	if want := []string{"edit:ge/**", "edit:old/**", "edit:src/gone.go"}; !slices.Equal(got, want) {
		t.Fatalf("dead = %v, want %v", got, want)
	}
}

// F-0727 crit. 4: untracked files alone do not make a project listed.
func TestProjectLintDeadTriggerUntrackedOnly(t *testing.T) {
	dir := repoWith(t)
	put(t, dir, "a.go")
	if got := deadTriggers(t, dir, "edit:gone.go"); got != nil {
		t.Fatalf("nothing versioned: %v", got)
	}
}

// F-0727 crit. 4: a child of git holding stdout open cannot outlast the budget.
func TestGitLsFilesDoesNotWaitForAChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake git is a shell script")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nsleep 5 &\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := gitLsFiles(context.Background(), t.TempDir()); !errors.Is(err, exec.ErrWaitDelay) {
		t.Fatalf("err = %v, want %v", err, exec.ErrWaitDelay)
	}
}
