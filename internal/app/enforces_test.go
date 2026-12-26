package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// enforceProject is a repository with files, all committed, a cache and a
// backend holding the active notes ids.
func enforceProject(t *testing.T, files map[string]string, ids ...string) (projDir, cacheDir, repoDir string) {
	t.Helper()
	projDir, cacheDir, repoDir = t.TempDir(), t.TempDir(), t.TempDir()
	gitIn(t, projDir, "init", "-q")
	gitIn(t, projDir, "config", "commit.gpgsign", "false")
	for f, text := range files {
		writeIn(t, projDir, f, text)
	}
	gitIn(t, projDir, "add", "-A")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "one")
	for _, id := range ids {
		if err := store.SaveNote(repoDir, store.Note{ID: id, Title: id, State: domain.NoteActive, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		writeIn(t, repoDir, "content/notes/"+id+".md", "the rule of "+id)
	}
	return projDir, cacheDir, repoDir
}

func writeIn(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// markOf is a comment line with a mark, split so that this file carries none.
func markOf(rest string) string { return "# " + lint.EnforceMarkWord + " " + rest + "\n" }

func markNames(marks []lint.EnforceMark) string {
	var s []string
	for _, m := range marks {
		s = append(s, m.ID+"@"+m.File)
	}
	return strings.Join(s, " ")
}

// F-0754 crit. 1, 6, 9, 15: every versioned file but the documents counts; the
// full reading waits for a commit, and a mark that goes away is seen at once.
func TestEnforceMarksReadsInFullOnlyOnANewCommit(t *testing.T) {
	proj, cache, _ := enforceProject(t, map[string]string{
		"a.sh": markOf("N-0001"), ".github/workflows/x.yml": markOf("N-0002 (ci)"),
		"README.md": markOf("N-0003"), ".docs/x.sh": markOf("N-0004"), "plain.go": "package x\n",
	})
	gitIn(t, proj, "config", "grep.fullName", "true") // a person's config does not move the paths
	writeIn(t, proj, "untracked.sh", markOf("N-0005"))
	read := func(want string) {
		t.Helper()
		marks, err := cachedEnforceMarks(cache, proj, true)
		if err != nil || markNames(marks) != want {
			t.Fatalf("marks = %q (%v), want %q", markNames(marks), err, want)
		}
	}
	read("N-0002@.github/workflows/x.yml N-0001@a.sh")
	writeIn(t, proj, "b.sh", markOf("N-0006"))
	gitIn(t, proj, "add", "b.sh")
	read("N-0002@.github/workflows/x.yml N-0001@a.sh") // the new one waits for the commit
	writeIn(t, proj, "a.sh", "echo\n")
	read("N-0002@.github/workflows/x.yml") // the one that left does not
	gitIn(t, proj, "commit", "-q", "-am", "two")
	read("N-0002@.github/workflows/x.yml N-0006@b.sh")

	if marks, err := cachedEnforceMarks(cache, t.TempDir(), true); err == nil || marks != nil {
		t.Errorf("outside a repository: %v, %v", marks, err)
	}
	other := filepath.Join(t.TempDir(), "wt") // each checkout has its own reading
	gitIn(t, proj, "worktree", "add", "-q", "--detach", other, "HEAD~1")
	if marks, err := cachedEnforceMarks(cache, other, true); err != nil || markNames(marks) != "N-0002@.github/workflows/x.yml N-0001@a.sh" {
		t.Errorf("worktree: %q, %v", markNames(marks), err)
	}
	read("N-0002@.github/workflows/x.yml N-0006@b.sh")
}

// F-0754 crit. 7, 8
func TestEnforceFindings(t *testing.T) {
	proj, cache, repo := enforceProject(t, map[string]string{"a.sh": markOf("N-0001, N-0002, N-0009, D-0001")}, "N-0001", "N-0002", "N-0003")
	n, _ := store.LoadNote(repo, "N-0002")
	n.State, n.SupersededBy = domain.NoteSuperseded, "N-0003"
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDecision(repo, store.Decision{ID: "D-0001", State: domain.DecisionActive}); err != nil {
		t.Fatal(err)
	}
	said := func() string {
		t.Helper()
		fs, err := EnforceFindings(cache, repo, proj)
		if err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, f := range fs {
			if !lint.Advisory(f.Rule) {
				t.Errorf("%s fails the lint", f.Rule)
			}
			s = append(s, f.Rule+" "+f.Entity+" "+f.Detail)
		}
		return strings.Join(s, "\n")
	}
	got := said()
	for _, want := range []string{"enforces-inactive N-0002 a.sh:1", "superseded by N-0003", "enforces-inactive N-0009", "does not exist"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Count(got, "\n") != 1 {
		t.Errorf("want two findings:\n%s", got)
	}
	if err := os.Remove(filepath.Join(proj, "a.sh")); err != nil {
		t.Fatal(err)
	}
	if got = said(); !strings.Contains(got, "enforces-gone N-0001 N-0001 had a check in a.sh") || strings.Contains(got, "N-0002") {
		t.Errorf("gone:\n%s", got)
	}
	if got = said(); got != "" {
		t.Errorf("said twice:\n%s", got)
	}
}

// F-0754 crit. 8: a branch that never had the mark lost no check; one that
// dropped it did, also when the commit that had it was rewritten.
func TestEnforceFindingsOnAnotherBranch(t *testing.T) {
	proj, cache, repo := enforceProject(t, map[string]string{"a.sh": markOf("N-0001")}, "N-0001", "N-0002")
	said := func() (s string) {
		t.Helper()
		fs, err := EnforceFindings(cache, repo, proj)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			s += f.Rule + " " + f.Entity + " "
		}
		return s
	}
	gitIn(t, proj, "switch", "-q", "-c", "old")
	gitIn(t, proj, "switch", "-q", "-c", "new")
	writeIn(t, proj, "b.sh", markOf("N-0002"))
	gitIn(t, proj, "add", "b.sh")
	gitIn(t, proj, "commit", "-q", "-m", "b")
	if got := said(); got != "" {
		t.Fatalf("new: %q", got)
	}
	gitIn(t, proj, "switch", "-q", "old")
	if got := said(); got != "" {
		t.Errorf("a branch without the mark: %q", got)
	}
	gitIn(t, proj, "switch", "-q", "new")
	said()
	gitIn(t, proj, "rm", "-q", "a.sh")
	gitIn(t, proj, "commit", "-q", "--amend", "-m", "b and no a")
	if got := said(); got != "enforces-gone N-0001 " {
		t.Errorf("an amended commit: %q", got)
	}
}

// F-0754: a read-only server reads the marks and keeps nothing.
func TestCachedEnforceMarksWithoutSaving(t *testing.T) {
	proj, cache, _ := enforceProject(t, map[string]string{"a.sh": markOf("N-0001")})
	if marks, err := cachedEnforceMarks(cache, proj, false); err != nil || markNames(marks) != "N-0001@a.sh" {
		t.Fatalf("marks = %q (%v)", markNames(marks), err)
	}
	if _, err := os.Stat(filepath.Join(cache, enforcesSubdir)); !os.IsNotExist(err) {
		t.Errorf("it wrote the cache: %v", err)
	}
}
