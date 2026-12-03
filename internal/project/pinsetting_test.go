package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestSettingsPinBranchDeclared: pin_branch is a dotless, project-scope,
// process-group string key an agent may write.
func TestSettingsPinBranchDeclared(t *testing.T) {
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "pin_branch" })
	if i < 0 {
		t.Fatal("registry lacks pin_branch")
	}
	s := settingsRegistry[i]
	if s.Group != "process" || s.Type != "string" || s.HumanOnly || !slices.Equal(s.Scopes, []string{ScopeProject}) {
		t.Errorf("pin_branch = %+v, want process, string, not human only, scope [project]", s)
	}
}

// TestSettingsSetPinBranch: set writes pin_branch and autocommit_lock = true
// on the root of .cernerc, above the first table, and the settings view reads
// the value back. F-0551 crit. 3
func TestSettingsSetPinBranch(t *testing.T) {
	projDir, _ := settingsFixture(t, "[graph]\nenabled = true\n", "", false)
	if err := SetSetting(projDir, "pin_branch", ScopeProject, "main"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	first := strings.Index(text, "[graph]")
	for _, line := range []string{`pin_branch = "main"`, "autocommit_lock = true"} {
		at := strings.Index(text, line)
		if at < 0 || at > first {
			t.Errorf("%q not above the first table in:\n%s", line, text)
		}
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PinBranch != "main" || !cfg.AutocommitLock {
		t.Errorf("config = pin %q, autocommit %v; want main, true", cfg.PinBranch, cfg.AutocommitLock)
	}
	if got := findSetting(t, ResolveSettings(projDir), "pin_branch"); got.Value != "main" || got.Origin != ScopeProject {
		t.Errorf("resolved = %v from %s, want main from project", got.Value, got.Origin)
	}
}

// TestSettingsUnsetPinBranch: unset takes pin_branch out and keeps
// autocommit_lock as it is. F-0551 crit. 4
func TestSettingsUnsetPinBranch(t *testing.T) {
	projDir, _ := settingsFixture(t, "[graph]\nenabled = true\n", "", false)
	if err := SetSetting(projDir, "pin_branch", ScopeProject, "main"); err != nil {
		t.Fatal(err)
	}
	if err := UnsetSetting(projDir, "pin_branch", ScopeProject); err != nil {
		t.Fatalf("UnsetSetting: %v", err)
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PinBranch != "" || !cfg.AutocommitLock {
		t.Errorf("config = pin %q, autocommit %v; want empty, true", cfg.PinBranch, cfg.AutocommitLock)
	}
	if err := UnsetSetting(projDir, "pin_branch", ScopeProject); !errors.Is(err, ErrSettingNotSet) {
		t.Errorf("second unset = %v, want ErrSettingNotSet", err)
	}
}
