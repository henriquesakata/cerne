package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// F-0797 crit. 2
func TestPlanSettingDeclared(t *testing.T) {
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "gates.plan" })
	if i < 0 {
		t.Fatal("gates.plan is not declared")
	}
	s := settingsRegistry[i]
	if s.Group != "process" || s.Type != "string" || s.Default != "standard" || !s.HumanOnly ||
		strings.Join(s.Enum, ",") != "standard,advanced" || strings.Join(s.Scopes, ",") != ScopeProject {
		t.Errorf("setting = %+v", s)
	}
}

// F-0797 crit. 1: absent or unknown reads as standard.
func TestPlanGateValues(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	for _, c := range []struct {
		gates    string
		advanced bool
		shown    string
	}{
		{``, false, "standard"},
		{`plan = "standard"`, false, "standard"},
		{`plan = "advanced"`, true, "advanced"},
		{`plan = "Advanced"`, false, "standard"},
		{`plan = "none"`, false, "standard"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("[gates]\n"+c.gates+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadConfig(dir)
		if err != nil {
			t.Fatalf("%q: %v", c.gates, err)
		}
		if got := cfg.Gates.PlanOnlyAdvanced(); got != c.advanced {
			t.Errorf("%q: advanced = %v, want %v", c.gates, got, c.advanced)
		}
		for _, r := range ResolveSettings(dir).Settings {
			if r.ID == "gates.plan" && r.Value != c.shown {
				t.Errorf("%q: the screen shows %v, want %s", c.gates, r.Value, c.shown)
			}
		}
	}
}

// F-0797 crit. 3
func TestPlanGateSurvivesAnotherWrite(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	if err := SaveConfig(dir, Config{ProjectID: "demo", Gates: GatesConfig{Plan: "advanced"}}); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.StaleReadyDays = 3
	if err := SaveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg, _, err = LoadConfig(dir); err != nil || cfg.Gates.Plan != "advanced" {
		t.Errorf("plan = %q, %v, want advanced", cfg.Gates.Plan, err)
	}
}
