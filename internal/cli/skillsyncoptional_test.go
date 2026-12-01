package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/project"
)

// syncOptional runs `cerne skill sync-optional` in dir, the way a git hook
// does: no flags, from the root of the tree.
func syncOptional(t *testing.T, dir string) (stdout, stderr string) {
	t.Helper()
	t.Chdir(dir)
	o, e, err := execCerneSplit(t, "skill", "sync-optional")
	if err != nil {
		t.Fatalf("skill sync-optional: %v\nstdout: %s\nstderr: %s", err, o, e)
	}
	return o, e
}

func TestSkillSyncOptionalAutoRefreshOff(t *testing.T) { // F-0545 crit. 5
	dir, _ := superpowersProject(t)
	if err := project.SetSuperpowersSkills(dir, true); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSettingValue(dir, "hooks.auto_refresh", project.ScopeProject, false); err != nil {
		t.Fatal(err)
	}
	o, e := syncOptional(t, dir)
	for _, name := range superpowersSkillNames {
		if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", name)); !os.IsNotExist(err) {
			t.Fatalf("%s written with hooks.auto_refresh off (stat %v)", name, err)
		}
	}
	if o != "" || e != "" {
		t.Fatalf("output with hooks.auto_refresh off:\nstdout: %q\nstderr: %q", o, e)
	}
}

func TestSkillSyncOptionalNoChangeWritesNothing(t *testing.T) { // F-0545 crit. 6
	dir, _ := superpowersProject(t)
	if err := project.SetSuperpowersSkills(dir, true); err != nil {
		t.Fatal(err)
	}
	o, _ := syncOptional(t, dir)
	if !strings.Contains(o, "cerne-brainstorming created in .claude/skills/cerne-brainstorming") {
		t.Fatalf("first sync does not say what it wrote:\n%s", o)
	}
	skill := filepath.Join(dir, ".claude", "skills", "cerne-brainstorming", "SKILL.md")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(skill, old, old); err != nil {
		t.Fatal(err)
	}
	o, e := syncOptional(t, dir)
	if o != "" || e != "" {
		t.Fatalf("second sync printed something:\nstdout: %q\nstderr: %q", o, e)
	}
	if info, err := os.Stat(skill); err != nil || !info.ModTime().Equal(old) {
		t.Fatalf("second sync rewrote %s (mtime %v, want %v, err %v)", skill, info.ModTime(), old, err)
	}
	// Off with the folders already gone: what every checkout of such a
	// project runs. Nothing printed, nothing created.
	if err := project.SetSuperpowersSkills(dir, false); err != nil {
		t.Fatal(err)
	}
	syncOptional(t, dir)
	if o, e := syncOptional(t, dir); o != "" || e != "" {
		t.Fatalf("sync with the choice off and no folders printed:\nstdout: %q\nstderr: %q", o, e)
	}
	if _, err := os.Stat(filepath.Dir(skill)); !os.IsNotExist(err) {
		t.Fatalf("choice off: %s still there (stat %v)", filepath.Dir(skill), err)
	}
}

func TestSkillSyncOptionalLeavesCanonicalSkills(t *testing.T) { // F-0545 crit. 7
	dir, _ := superpowersProject(t)
	guide := filepath.Join(dir, ".claude", "skills", "cerne-authoring", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(guide), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(guide, []byte("edited by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		if err := project.SetSuperpowersSkills(dir, on); err != nil {
			t.Fatal(err)
		}
		syncOptional(t, dir)
		_, err := os.Stat(filepath.Join(dir, ".claude", "skills", "cerne-writing-plans"))
		if on == os.IsNotExist(err) {
			t.Fatalf("superpowers=%v: cerne-writing-plans present=%v", on, err == nil)
		}
		if raw, _ := os.ReadFile(guide); string(raw) != "edited by hand" {
			t.Fatalf("superpowers=%v: cerne-authoring rewritten:\n%s", on, raw)
		}
	}
}
