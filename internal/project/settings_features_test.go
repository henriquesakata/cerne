package project

import (
	"slices"
	"testing"
)

// F-0589 crit. 1: features.enabled is a project-scope bool, default on, human-only.
func TestFeaturesEnabledSettingDeclared(t *testing.T) {
	var s Setting
	for _, r := range settingsRegistry {
		if r.ID == "features.enabled" {
			s = r
		}
	}
	if s.Type != "bool" || s.Default != true || !slices.Equal(s.Scopes, []string{ScopeProject}) || !s.HumanOnly || s.Description == "" {
		t.Fatalf("features.enabled = %+v, want bool, default true, scopes [project], human-only", s)
	}
}

// F-0589 crit. 1, 9: the helper follows the stored value and fails open.
func TestFeaturesEnabledHelper(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	if !FeaturesEnabled(projDir) {
		t.Fatal("unset: want on")
	}
	if err := SetSetting(projDir, "features.enabled", ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if FeaturesEnabled(projDir) {
		t.Error("false: want off")
	}
	if err := SetSetting(projDir, "features.enabled", ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if !FeaturesEnabled(projDir) {
		t.Error("back to true: want on")
	}
}
