package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

const superpowersKey = "skills.superpowers"

var superpowersNames = []string{"cerne-brainstorming", "cerne-writing-plans"}

// superpowersSettingProject is a .cernerc folder with Claude Code and Cursor
// detected (the default agent set leaves Claude Code out of a project without
// .claude/, F-0630) and a private host scope.
func superpowersSettingProject(t *testing.T) string {
	t.Helper()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/b"}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".claude", ".cursor", "sub"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// optionalOnDisk counts the optional skill folders in .claude/skills and in
// Cursor's skills folder.
func optionalOnDisk(dir string) int {
	n := 0
	for _, root := range []string{".claude/skills", ".cursor/skills"} {
		for _, name := range superpowersNames {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(root), name, "SKILL.md")); err == nil {
				n++
			}
		}
	}
	return n
}

// TestSuperpowersSettingMovesTheFolders: turning skills.superpowers on through
// a setting write installs both skills wherever cerne delivers skills; turning
// it off, as a false or as an unset, deletes them and then the choice, and
// leaves the canonical guide (F-0544).
func TestSuperpowersSettingMovesTheFolders(t *testing.T) { // F-0544 crit. 2, 3
	dir := superpowersSettingProject(t)
	turnOn := []func() ([]skills.Result, error){
		func() ([]skills.Result, error) {
			return SetSettingValue(dir, superpowersKey, project.ScopeProject, true)
		},
		// The CLI literal, from a folder below the project root.
		func() ([]skills.Result, error) {
			return SetSetting(filepath.Join(dir, "sub"), superpowersKey, project.ScopeProject, "true")
		},
	}
	// Every off follows each on, in a fixed order.
	turnOff := []struct {
		name string
		off  func() ([]skills.Result, error)
	}{
		{"false", func() ([]skills.Result, error) {
			return SetSettingValue(dir, superpowersKey, project.ScopeProject, false)
		}},
		{"cli false", func() ([]skills.Result, error) { return SetSetting(dir, superpowersKey, project.ScopeProject, "false") }},
		{"unset", func() ([]skills.Result, error) { return UnsetSetting(dir, superpowersKey, project.ScopeProject) }},
	}
	for i, tc := range append(turnOff, turnOff...) {
		name, off, on := tc.name, tc.off, turnOn[i/len(turnOff)]
		res, err := on()
		if err != nil {
			t.Fatalf("%s: turning on: %v", name, err)
		}
		if !project.SuperpowersSkills(dir) || optionalOnDisk(dir) != 4 {
			t.Fatalf("%s: after on, choice %v and %d of 4 folders", name, project.SuperpowersSkills(dir), optionalOnDisk(dir))
		}
		if !slices.ContainsFunc(res, func(r skills.Result) bool { return r.Skill == "cerne-brainstorming" }) {
			t.Errorf("%s: on reports no skill result: %+v", name, res)
		}
		res, err = off()
		if err != nil {
			t.Fatalf("%s: turning off: %v", name, err)
		}
		if project.SuperpowersSkills(dir) || optionalOnDisk(dir) != 0 {
			t.Fatalf("%s: after off, choice %v and %d folders left", name, project.SuperpowersSkills(dir), optionalOnDisk(dir))
		}
		if !slices.ContainsFunc(res, func(r skills.Result) bool { return r.Status == skills.StatusRemoved }) {
			t.Errorf("%s: off reports no removal: %+v", name, res)
		}
		if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "cerne-authoring", "SKILL.md")); err != nil {
			t.Errorf("%s: the canonical guide is gone: %v", name, err)
		}
	}
	// An unset of a choice never stored is "nothing to unset", as for any key.
	if _, err := UnsetSetting(dir, superpowersKey, project.ScopeProject); !errors.Is(err, project.ErrSettingNotSet) {
		t.Errorf("unset with no choice = %v, want ErrSettingNotSet", err)
	}
}

// TestSuperpowersSettingRefusals: a folder that cannot be deleted refuses the
// off and keeps the choice; a wrong value or scope is the registry's refusal,
// with nothing installed; any other key is the registry's own write (F-0544).
func TestSuperpowersSettingRefusals(t *testing.T) { // F-0544 crit. 4
	dir := superpowersSettingProject(t)
	if _, err := SetSettingValue(dir, superpowersKey, project.ScopeHost, true); !errors.Is(err, project.ErrSettingScope) {
		t.Errorf("host scope = %v, want ErrSettingScope", err)
	}
	if _, err := SetSettingValue(dir, superpowersKey, project.ScopeProject, "yes"); !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Errorf("a string value = %v, want ErrInvalidSettingValue", err)
	}
	if _, err := SetSetting(dir, superpowersKey, project.ScopeProject, "on"); !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Errorf("the literal on = %v, want ErrInvalidSettingValue", err)
	}
	if project.SuperpowersSkills(dir) || optionalOnDisk(dir) != 0 {
		t.Fatalf("a refused write installed something: choice %v, %d folders", project.SuperpowersSkills(dir), optionalOnDisk(dir))
	}
	if res, err := SetSetting(dir, "wiki.enabled", project.ScopeProject, "false"); err != nil || res != nil {
		t.Errorf("another key: results %v, err %v; want the registry write alone", res, err)
	}

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot delete from")
	}
	if _, err := SetSettingValue(dir, superpowersKey, project.ScopeProject, true); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, ".cursor", "skills")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	_, err := UnsetSetting(dir, superpowersKey, project.ScopeProject)
	if !errors.Is(err, skills.ErrOptionalLeft) {
		t.Fatalf("off with an undeletable folder = %v, want ErrOptionalLeft", err)
	}
	if !project.SuperpowersSkills(dir) {
		t.Error("the choice was removed although a folder is still there")
	}
}

// F-0630 crit. 4: in a project with Copilot alone the optional skills go to
// .github/skills and Claude Code's folder is not born.
func TestApplySuperpowersCopilotOnly(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/b"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SetSettingValue(dir, superpowersKey, project.ScopeProject, true); err != nil {
		t.Fatal(err)
	}
	for _, name := range superpowersNames {
		if _, err := os.Stat(filepath.Join(dir, ".github", "skills", name, "SKILL.md")); err != nil {
			t.Errorf("%s not in .github/skills: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude")); !os.IsNotExist(err) {
		t.Errorf(".claude was created (stat err %v)", err)
	}
}
