package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestSuperpowersSkillsChoice: the choice is one [skills] line of the
// project's own .cernerc; turning it off gives the file back byte for byte,
// and a folder without .cernerc is refused instead of getting one.
func TestSuperpowersSkillsChoice(t *testing.T) { // F-0542 crit. 1, 3
	dir := t.TempDir()
	path := filepath.Join(dir, configFilename)
	orig := "# mine\nproject_id = \"p\"\nbackend = \"/b\"\n\n[gates]\napprove = \"human\"\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if SuperpowersSkills(dir) {
		t.Fatal("SuperpowersSkills = true before the choice")
	}
	if err := SetSuperpowersSkills(dir, true); err != nil {
		t.Fatalf("SetSuperpowersSkills(true): %v", err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "[skills]\nsuperpowers = true\n") || !strings.HasPrefix(string(raw), orig) {
		t.Fatalf(".cernerc after the choice:\n%s", raw)
	}
	if !SuperpowersSkills(dir) {
		t.Fatal("SuperpowersSkills = false after the choice")
	}
	if cfg, _, err := LoadConfig(dir); err != nil || !cfg.Skills.Superpowers {
		t.Fatalf("LoadConfig: skills.superpowers = %v (%v), want true", cfg.Skills.Superpowers, err)
	}
	if err := SetSuperpowersSkills(dir, false); err != nil {
		t.Fatalf("SetSuperpowersSkills(false): %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != orig {
		t.Fatalf(".cernerc after removing the choice:\n%s\nwant:\n%s", raw, orig)
	}
	if SuperpowersSkills(dir) {
		t.Fatal("SuperpowersSkills = true after removing the choice")
	}

	bare := t.TempDir()
	if err := SetSuperpowersSkills(bare, true); !errors.Is(err, ErrNoProject) {
		t.Fatalf("SetSuperpowersSkills without .cernerc = %v, want ErrNoProject", err)
	}
	if _, err := os.Stat(filepath.Join(bare, configFilename)); !os.IsNotExist(err) {
		t.Fatalf("a .cernerc was created in a folder without a project (stat %v)", err)
	}
}

// TestSaveConfigKeepsSkillsChoice: a config saved whole keeps [skills], so a
// rewrite never drops the choice the renewals read.
func TestSaveConfigKeepsSkillsChoice(t *testing.T) { // F-0542 crit. 2
	dir := t.TempDir()
	if err := SaveConfig(dir, Config{ProjectID: "p", Backend: "/b", Skills: SkillsConfig{Superpowers: true}}); err != nil {
		t.Fatal(err)
	}
	if !SuperpowersSkills(dir) {
		raw, _ := os.ReadFile(filepath.Join(dir, configFilename))
		t.Fatalf("SaveConfig dropped [skills] superpowers:\n%s", raw)
	}
}

// TestSuperpowersSetting: skills.superpowers is a registry key, a bool off by
// default, project scope only, in the integrations group, read from the same
// [skills] line the renewals read.
func TestSuperpowersSetting(t *testing.T) { // F-0544 crit. 1
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "skills.superpowers" })
	if i < 0 {
		t.Fatal("skills.superpowers is not in the settings registry")
	}
	s := settingsRegistry[i]
	if s.Type != "bool" || s.Default != false || s.Group != "integrations" || s.HumanOnly ||
		s.Title == "" || s.Description == "" || !slices.Equal(s.Scopes, []string{ScopeProject}) {
		t.Fatalf("skills.superpowers = %+v, want bool, default false, scopes [project], group integrations, not human-only", s)
	}

	off, _ := settingsFixture(t, "", "", false)
	if got := findSetting(t, ResolveSettings(off), "skills.superpowers"); got.Value != false || got.Origin != OriginDefault {
		t.Errorf("no choice: value %v from %s, want false from default", got.Value, got.Origin)
	}
	if err := SetSetting(off, "skills.superpowers", ScopeHost, "true"); !errors.Is(err, ErrSettingScope) {
		t.Errorf("host scope write = %v, want ErrSettingScope", err)
	}

	on, _ := settingsFixture(t, "\n[skills]\nsuperpowers = true\n", "", false)
	if got := findSetting(t, ResolveSettings(on), "skills.superpowers"); got.Value != true || got.Origin != ScopeProject {
		t.Errorf("chosen: value %v from %s, want true from project", got.Value, got.Origin)
	}
	if !SuperpowersSkills(on) {
		t.Error("the registry and SuperpowersSkills disagree on the same .cernerc")
	}
}
