package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// F-0785 crit. 9
func TestSpecReviewSettingDeclared(t *testing.T) {
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "gates.spec_review" })
	if i < 0 {
		t.Fatal("gates.spec_review is not declared")
	}
	s := settingsRegistry[i]
	if s.Group != "process" || s.Type != "string" || s.Default != "on" || !s.HumanOnly ||
		strings.Join(s.Enum, ",") != "off,on,required" || strings.Join(s.Scopes, ",") != ScopeProject {
		t.Errorf("setting = %+v", s)
	}
	if !strings.Contains(s.Description, "tokens") {
		t.Errorf("the description does not say the critic pass spends tokens: %s", s.Description)
	}
}

// F-0785 crit. 9: absent or unknown reads as on.
func TestSpecReviewValues(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	for _, c := range []struct{ gates, mode string }{
		{``, "on"},
		{`spec_review = "on"`, "on"},
		{`spec_review = "off"`, "off"},
		{`spec_review = "required"`, "required"},
		{`spec_review = "Required"`, "on"},
		{`spec_review = "never"`, "on"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("[gates]\n"+c.gates+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _, err := LoadConfig(dir)
		if err != nil {
			t.Fatalf("%q: %v", c.gates, err)
		}
		if got := cfg.Gates.SpecReviewMode(); got != c.mode {
			t.Errorf("%q: mode = %s, want %s", c.gates, got, c.mode)
		}
		for _, r := range ResolveSettings(dir).Settings {
			if r.ID == "gates.spec_review" && r.Value != c.mode {
				t.Errorf("%q: the screen shows %v, want %s", c.gates, r.Value, c.mode)
			}
		}
		if err := SaveConfig(dir, cfg); err != nil {
			t.Fatal(err)
		}
		if again, _, err := LoadConfig(dir); err != nil || again.Gates.SpecReview != cfg.Gates.SpecReview {
			t.Errorf("%q: lost by a write: %q %v", c.gates, again.Gates.SpecReview, err)
		}
	}
}
