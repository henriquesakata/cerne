package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// F-0789 crit. 1
func TestBugCheckSetting(t *testing.T) {
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "gates.bug_check" })
	if i < 0 {
		t.Fatal("gates.bug_check is not declared")
	}
	s := settingsRegistry[i]
	if s.Group != "process" || s.Type != "string" || s.Default != "on" || !s.HumanOnly ||
		strings.Join(s.Enum, ",") != "on,off" || strings.Join(s.Scopes, ",") != ScopeProject {
		t.Errorf("setting = %+v", s)
	}
	for _, want := range []string{"independent agent", "tokens", "gates.accept", "risk", "no person"} {
		if !strings.Contains(s.Description, want) {
			t.Errorf("description lacks %q: %s", want, s.Description)
		}
	}
}

// F-0789 crit. 1: absent, empty or misspelled is on; any other value is off.
func TestBugCheckValues(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	cases := []struct {
		gates string
		on    bool
		shown string
	}{
		{``, true, "on"},
		{`bug_check = "on"`, true, "on"},
		{`bug_check = ""`, true, "on"},
		{`bug_chek = "off"`, true, "on"},
		{`bug_check = "off"`, false, "off"},
		{`bug_check = "On"`, false, "off"},
		{`bug_check = "auto"`, false, "off"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("[gates]\n"+c.gates+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadConfig(dir)
		if err != nil {
			t.Fatalf("%q: %v", c.gates, err)
		}
		if got := cfg.Gates.BugCheckEnabled(); got != c.on {
			t.Errorf("%q: enabled = %v, want %v", c.gates, got, c.on)
		}
		for _, r := range ResolveSettings(dir).Settings {
			if r.ID == "gates.bug_check" && r.Value != c.shown {
				t.Errorf("%q: the screen shows %v, want %s", c.gates, r.Value, c.shown)
			}
		}
	}
}
