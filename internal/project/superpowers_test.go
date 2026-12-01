package project

import (
	"errors"
	"os"
	"path/filepath"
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
