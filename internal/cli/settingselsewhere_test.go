package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/project"
)

// worktreesOf turns projDir into a repository with its .cernerc committed and
// returns a function adding a linked worktree with body appended to its copy.
func worktreesOf(t *testing.T, projDir string) func(name, body string) string {
	t.Helper()
	old := project.ElsewhereBudget
	project.ElsewhereBudget = time.Minute // never the real clock
	t.Cleanup(func() { project.ElsewhereBudget = old })
	gitRun(t, projDir, "init", "-q")
	gitRun(t, projDir, "add", ".cernerc")
	gitRun(t, projDir, "commit", "-q", "-m", "init")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return func(name, body string) string {
		t.Helper()
		wt := filepath.Join(root, name)
		gitRun(t, projDir, "worktree", "add", "-q", "-b", name, wt)
		cfg := filepath.Join(wt, ".cernerc")
		data, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		mustWrite(t, cfg, string(data)+"\n"+body)
		return wt
	}
}

const onlyThisCopy = "note: only this copy's .cernerc changed; the other worktrees get it once it is committed and merged\n"

// F-0728 crit. 1: a project-scope write in a repository with more than one
// worktree says only this copy changed.
func TestSettingsSetSaysOnlyThisCopy(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	add := worktreesOf(t, projDir)
	set := []string{"settings", "set", "dream.enabled", "true", "--scope", "project", "--dir", projDir}
	unset := []string{"settings", "unset", "dream.enabled", "--scope", "project", "--dir", projDir}
	says := func(args []string, want bool) {
		t.Helper()
		out, err := execCerne(t, args...)
		if err != nil || strings.Contains(out, onlyThisCopy) != want {
			t.Errorf("%v (want the note: %v): %v\n%s", args[1:3], want, err, out)
		}
	}
	says(set, false) // one worktree
	says(unset, false)
	add("a", "")
	add("b", "")
	says(set, true)
	says(unset, true)
	says([]string{"settings", "set", "notes.suggest_max", "4", "--scope", "host", "--dir", projDir}, false)

	noGit, _ := settingsProject(t, "")
	says([]string{"settings", "set", "dream.enabled", "true", "--scope", "project", "--dir", noGit}, false)
}

// F-0728 crit. 2: get names the value, folder and branch on stderr, and its
// stdout stays byte for byte.
func TestSettingsGetSaysElsewhere(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	add := worktreesOf(t, projDir)
	gets := [][]string{
		{"settings", "get", "dream.enabled"},
		{"settings", "get", "dream.enabled", "--show-origin", "--show-scope", "--all"},
	}
	var before []string
	for _, args := range gets {
		out, errOut, err := execCerneSplit(t, append(args, "--dir", projDir)...)
		if err != nil || errOut != "" {
			t.Fatalf("%v alone: %v, stderr %q", args, err, errOut)
		}
		before = append(before, out)
	}
	wt := add("on", "[dream]\nenabled = true\n")
	add("old", "")
	want := "note: dream.enabled has another value in another worktree, not in effect here: true in " + wt + " (branch on)\n"
	for i, args := range gets {
		out, errOut, err := execCerneSplit(t, append(args, "--dir", projDir)...)
		if err != nil || out != before[i] || errOut != want {
			t.Errorf("%v: %v\nstdout %q want %q\nstderr %q want %q", args, err, out, before[i], errOut, want)
		}
	}
}
