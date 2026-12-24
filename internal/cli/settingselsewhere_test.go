package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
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

const onlyThisCopy = "; worktrees with their own .cernerc get it once it is committed and merged\n"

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
		file := filepath.Join(args[len(args)-1], ".cernerc")
		if err != nil || strings.Contains(out, "note: this write changed only ") != want ||
			want && !strings.Contains(out, file+onlyThisCopy) {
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

// F-0728 crit. 3, 6: a command refused because a key is off says where it is
// on; without a difference the refusal reads byte for byte as before, and the
// value over there never takes effect.
func TestRefusalsSayWhereTheKeyIsOn(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	add := worktreesOf(t, projDir)
	cases := []struct {
		id   string
		is   error
		text string
		args []string
	}{
		{"dream.enabled", errDreamOff, "dream.enabled is off — the project owner turns it on with 'cerne settings set dream.enabled true --scope project'", []string{"dream"}},
		{"links.suggest", errLinksSuggestOff, "links.suggest is off — the project owner turns it on with 'cerne settings set links.suggest true --scope project'", []string{"links", "suggest"}},
		{"ask.semantic", errWarmSemanticOff, errWarmSemanticOff.Error(), []string{"ask", "--warm"}},
		{"features.enabled", app.ErrFeaturesDisabled, "the feature flow is off: features.enabled is off in this project; a person turns it on with: cerne settings set features.enabled true --scope project", []string{"feature", "new", "X", "--context", "y"}},
		{"references.archive", app.ErrArchiveOff, "references.archive is off: nothing is sent; a human turns it on in the Settings screen of cerne ui", []string{"reference", "archive"}},
		{"mirror.enabled", app.ErrMirrorOff, "mirror is off: a human turns on mirror.enabled in the Settings screen of cerne ui", []string{"mirror", "sync"}},
	}
	for _, tc := range cases {
		_, err := execCerne(t, append(tc.args, "--dir", projDir)...)
		if !errors.Is(err, tc.is) || err.Error() != tc.text {
			t.Errorf("%s alone: %v", tc.id, err)
		}
	}
	wt := add("on", "")
	for _, tc := range cases {
		if err := project.SetSetting(wt, tc.id, project.ScopeProject, "true"); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(id string, is error, text string, args []string) {
		t.Helper()
		want := text + "\nnote: " + id + " is on in another worktree: true in " + wt + " (branch on); that value does not apply here"
		_, err := execCerne(t, append(args, "--dir", projDir)...)
		if !errors.Is(err, is) || err.Error() != want {
			t.Errorf("%s: %v\nwant %s", id, err, want)
		}
	}
	for _, tc := range cases {
		refused(tc.id, tc.is, tc.text, tc.args)
	}
	// The cards window is refused only once the pass itself is on here.
	for dir, id := range map[string]string{projDir: "dream.enabled", wt: "dream.delivered_cards"} {
		if err := project.SetSetting(dir, id, project.ScopeProject, "true"); err != nil {
			t.Fatal(err)
		}
	}
	refused("dream.delivered_cards", errDreamCardsOff,
		"--cards-since needs dream.delivered_cards on — the project owner turns it on with 'cerne settings set dream.delivered_cards true --scope project'",
		[]string{"dream", "--cards-since", "2026-01-01"})
}
