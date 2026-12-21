package project

import (
	"slices"
	"testing"
)

// F-0700 crit. 6: notes.suggest_max is an integer in Integrations, default 3,
// project and host scoped, read back by NoteSuggestMax.
func TestNoteSuggestMaxSetting(t *testing.T) {
	s := dreamSetting(t, "notes.suggest_max")
	if s.Group != "integrations" || s.Type != "int" || s.Default != int64(3) || s.Description == "" ||
		!slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) {
		t.Fatalf("notes.suggest_max = %+v", s)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if n := NoteSuggestMax(projDir); n != 3 {
		t.Fatalf("default = %d, want 3", n)
	}
	if err := SetSetting(projDir, "notes.suggest_max", ScopeProject, "5"); err != nil {
		t.Fatal(err)
	}
	if n := NoteSuggestMax(projDir); n != 5 {
		t.Fatalf("set = %d, want 5", n)
	}
}
