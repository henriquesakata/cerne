package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

func gitCommitAll(t *testing.T, dir, path string) {
	t.Helper()
	for _, args := range [][]string{
		{"add", "-f", path},
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func resultFor(rs []Result, skill string) (Result, bool) {
	for _, r := range rs {
		if r.Skill == skill {
			return r, true
		}
	}
	return Result{}, false
}

// F-0630 crit. 6
func TestPruneCopilotDuplicates(t *testing.T) {
	dir := gitRepo(t)
	writeAt(t, dir, ".claude/settings.json", wiredSettings)
	writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", "old copy")
	writeAt(t, dir, ".claude/skills/cerne-authoring/SKILL.md", "claude copy")
	writeAt(t, dir, ".claude/skills/learned-x/SKILL.md", "made "+managedMarker)
	writeAt(t, dir, ".github/skills/learned-x/SKILL.md", "made "+managedMarker)
	writeAt(t, dir, ".github/skills/learned-y/SKILL.md", "written by hand")
	writeAt(t, dir, ".github/skills/minha-skill/SKILL.md", "mine")
	writeAt(t, dir, ".github/skills/cerne-brainstorming/SKILL.md", "tracked copy")
	gitCommitAll(t, dir, ".github/skills/cerne-brainstorming")
	writeAt(t, dir, ".claude/skills/cerne-brainstorming/SKILL.md", "claude copy")
	writeAt(t, dir, ".claude/skills/cerne-writing-plans/SKILL.md", "claude copy")
	linkOK := runtime.GOOS != "windows"
	if linkOK {
		out := t.TempDir()
		writeAt(t, out, "SKILL.md", "elsewhere")
		if err := os.Symlink(out, filepath.Join(dir, ".github/skills/cerne-writing-plans")); err != nil {
			linkOK = false
		}
	}

	rs := pruneCopilotDuplicates(dir)

	for _, gone := range []string{"cerne-authoring", "learned-x"} {
		if exists(dir, ".github/skills/"+gone) {
			t.Errorf("%s was not removed", gone)
		}
		if r, ok := resultFor(rs, gone); !ok || r.Status != StatusRemoved {
			t.Errorf("%s result = %+v, %v; want removed", gone, r, ok)
		}
	}
	for _, kept := range []string{"learned-y", "minha-skill"} {
		if !exists(dir, ".github/skills/"+kept+"/SKILL.md") {
			t.Errorf("%s was removed", kept)
		}
		if r, ok := resultFor(rs, kept); ok {
			t.Errorf("%s has a result: %+v", kept, r)
		}
	}
	r, ok := resultFor(rs, "cerne-brainstorming")
	if !exists(dir, ".github/skills/cerne-brainstorming/SKILL.md") || !ok || r.Status != StatusSkipped ||
		!strings.Contains(r.Note, "git rm -r .github/skills/cerne-brainstorming") {
		t.Errorf("tracked copy: result %+v, %v", r, ok)
	}
	if linkOK {
		r, ok := resultFor(rs, "cerne-writing-plans")
		if !ok || r.Status != StatusSkipped || !strings.Contains(r.Note, "symlink") {
			t.Errorf("symlinked copy: result %+v, %v", r, ok)
		}
	}
	if !exists(dir, ".github/skills") {
		t.Error(".github/skills is Copilot's detection marker and must stay")
	}
}

// F-0630 crit. 6
func TestPruneCopilotDuplicatesWithoutClaude(t *testing.T) {
	dir := gitRepo(t)
	writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", "the only copy")
	if rs := pruneCopilotDuplicates(dir); len(rs) != 0 {
		t.Fatalf("results without Claude: %+v", rs)
	}
	if !exists(dir, ".github/skills/cerne-authoring/SKILL.md") {
		t.Fatal("the Copilot-only copy was removed")
	}
}

// F-0630 crit. 6
func TestPruneCopilotDuplicatesOutsideGit(t *testing.T) {
	t.Run("not a repository: managed copies go", func(t *testing.T) {
		dir := t.TempDir()
		writeAt(t, dir, ".claude/settings.json", wiredSettings)
		writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", "old copy")
		writeAt(t, dir, ".claude/skills/cerne-authoring/SKILL.md", "claude copy")
		rs := pruneCopilotDuplicates(dir)
		if r, ok := resultFor(rs, "cerne-authoring"); !ok || r.Status != StatusRemoved || exists(dir, ".github/skills/cerne-authoring") {
			t.Fatalf("result %+v, %v", r, ok)
		}
	})
	t.Run("another git error holds the prune", func(t *testing.T) {
		dir := t.TempDir()
		writeAt(t, dir, ".claude/settings.json", wiredSettings)
		writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", "old copy")
		writeAt(t, dir, ".claude/skills/cerne-authoring/SKILL.md", "claude copy")
		writeAt(t, dir, ".git", "not a git dir") // a .git that cannot be opened
		rs := pruneCopilotDuplicates(dir)
		r, ok := resultFor(rs, "cerne-authoring")
		if !ok || r.Status != StatusSkipped || r.Note == "" || !exists(dir, ".github/skills/cerne-authoring/SKILL.md") {
			t.Fatalf("result %+v, %v", r, ok)
		}
	})
}

// F-0630 crit. 6
func TestStaleNamesUntrackedCopilotDuplicate(t *testing.T) {
	dir := gitRepo(t)
	writeAt(t, dir, ".claude/settings.json", wiredSettings)
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", "old copy")
	writeAt(t, dir, ".github/skills/cerne-brainstorming/SKILL.md", "tracked copy")
	gitCommitAll(t, dir, ".github/skills/cerne-brainstorming")
	got := Stale(dir)
	var named, tracked bool
	for _, n := range got {
		named = named || n == "cerne-authoring (copilot: duplicate in .github/skills)"
		tracked = tracked || strings.Contains(n, "cerne-brainstorming")
	}
	if !named || tracked {
		t.Fatalf("Stale = %v; want the untracked duplicate named and the tracked one not", got)
	}
}

// F-0630 crit. 6: a copy is dropped only once .claude/skills holds one Copilot
// can read; a skipped delivery there leaves the .github copy as the guide.
func TestPruneKeepsTheCopyWhenClaudeDeliveryIsSkipped(t *testing.T) {
	dir := gitRepo(t)
	writeAt(t, dir, ".claude/settings.json", wiredSettings)
	writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", "the only readable copy")
	empty := t.TempDir() // a symlink target with no SKILL.md
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(empty, filepath.Join(dir, ".claude", "skills", "cerne-authoring")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := InstallProviders(dir, "copilot"); err != nil {
		t.Fatal(err)
	}
	if !exists(dir, ".github/skills/cerne-authoring/SKILL.md") {
		t.Fatal("the .github copy was deleted although .claude/skills holds none")
	}
	if got := Stale(dir); strings.Contains(strings.Join(got, ","), "duplicate") {
		t.Errorf("Stale names a duplicate that is the only copy: %v", got)
	}
}
