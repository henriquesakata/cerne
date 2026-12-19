package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// learnedSettingProject is a project with a promoted note in its cached
// backend and a generated learned-* folder in each of the three skills trees.
func learnedSettingProject(t *testing.T) string {
	t.Helper()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	dir := t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/b"}); err != nil {
		t.Fatal(err)
	}
	cache, err := project.CacheDir("p")
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(cache, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "content", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	n := store.Note{ID: "N-0001", Title: "Release tag", State: domain.NoteActive, Skill: "Tag a release"}
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "content", "notes", "N-0001.md"), []byte("body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".claude/skills", ".cursor/skills", ".github/skills"} {
		f := filepath.Join(dir, filepath.FromSlash(d), "learned-old", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("Generated from N-9 by `cerne skill sync`\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// a folder of another origin stays whatever the key says
	other := filepath.Join(dir, ".claude", "skills", "mine", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func learnedFolders(dir string) (n int) {
	for _, d := range []string{".claude/skills", ".cursor/skills", ".github/skills"} {
		m, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(d), "learned-*"))
		n += len(m)
	}
	return n
}

// F-0663 crit. 7: off removes every generated learned-* folder at once.
func TestLearnedSkillsSettingOffRemovesAndBlocks(t *testing.T) {
	dir := learnedSettingProject(t)
	if _, err := SetSetting(dir, "skills.learned", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if got := learnedFolders(dir); got != 0 {
		t.Fatalf("%d learned-* folders left after off", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "mine", "SKILL.md")); err != nil {
		t.Fatalf("a skill of another origin was touched: %v", err)
	}
	if project.LearnedSkills(dir) {
		t.Fatal("LearnedSkills still true")
	}
}

// F-0663 crit. 7: back on, the promoted entities are recreated at once; the
// unset goes back to the default (on) the same way.
func TestLearnedSkillsSettingOnRestoresPromoted(t *testing.T) {
	dir := learnedSettingProject(t)
	if _, err := SetSettingValue(dir, "skills.learned", project.ScopeProject, false); err != nil {
		t.Fatal(err)
	}
	if _, err := SetSettingValue(dir, "skills.learned", project.ScopeProject, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "learned-tag-a-release", "SKILL.md")); err != nil {
		t.Fatalf("promoted skill not recreated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "learned-old")); !os.IsNotExist(err) {
		t.Fatal("an unpromoted folder came back")
	}
	if _, err := SetSetting(dir, "skills.learned", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := UnsetSetting(dir, "skills.learned", project.ScopeProject); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "learned-tag-a-release", "SKILL.md")); err != nil {
		t.Fatalf("unset did not restore: %v", err)
	}
}

// F-0663 crit. 7: a spelling the setting does not accept is refused before any
// folder moves, and an unreadable backend never empties the folders.
func TestLearnedSkillsSettingRefusalsLeaveDisk(t *testing.T) {
	dir := learnedSettingProject(t)
	before := learnedFolders(dir)
	for _, raw := range []string{"False", "0", "no"} {
		if _, err := SetSetting(dir, "skills.learned", project.ScopeProject, raw); !errors.Is(err, project.ErrInvalidSettingValue) {
			t.Fatalf("%q: err = %v", raw, err)
		}
		if got := learnedFolders(dir); got != before {
			t.Fatalf("%q: folders %d -> %d", raw, before, got)
		}
	}
	if _, err := SetSetting(dir, "skills.learned", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	cache, _ := project.CacheDir("p")
	if err := os.RemoveAll(filepath.Join(cache, "repo")); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, ".claude", "skills", "learned-keep", "SKILL.md")
	_ = os.MkdirAll(filepath.Dir(f), 0o755)
	_ = os.WriteFile(f, []byte("by `cerne skill sync`"), 0o644)
	cernerc := filepath.Join(dir, ".cernerc")
	rawBefore, _ := os.ReadFile(cernerc)
	if _, err := SetSetting(dir, "skills.learned", project.ScopeProject, "true"); err == nil {
		t.Fatal("on with an unreadable backend succeeded")
	}
	if rawAfter, _ := os.ReadFile(cernerc); string(rawAfter) != string(rawBefore) {
		t.Fatalf("the key was written although the on failed:\n%s", rawAfter)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatalf("folder deleted by an on with no backend: %v", err)
	}
}
