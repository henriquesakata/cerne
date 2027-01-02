package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// F-0828 crit. 6: ask.model is a human-only ai key of both scopes, empty by
// default, written, read and cleared like any other.
func TestAskModelSetting(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("project_id = \"p\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(settingsRegistry, func(s Setting) bool { return s.ID == "ask.model" })
	if i < 0 {
		t.Fatal("ask.model is not declared")
	}
	s := settingsRegistry[i]
	if s.Group != "ai" || s.Type != "string" || s.Default != "" || !s.HumanOnly || !slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) {
		t.Errorf("declared as %+v", s)
	}
	for _, scope := range []string{ScopeHost, ScopeProject} {
		if err := SetSetting(dir, "ask.model", scope, "model-"+scope); err != nil {
			t.Fatal(err)
		}
		if got := AskModel(dir); got != "model-"+scope {
			t.Errorf("%s: AskModel = %q", scope, got)
		}
		// F-0828 crit. 10: a leading dash is refused at the write.
		if err := SetSetting(dir, "ask.model", scope, "--dangerously-skip-permissions"); !errors.Is(err, ErrInvalidSettingValue) {
			t.Errorf("%s: dash = %v, want ErrInvalidSettingValue", scope, err)
		}
	}
	for _, scope := range []string{ScopeProject, ScopeHost} {
		if err := UnsetSetting(dir, "ask.model", scope); err != nil {
			t.Fatal(err)
		}
	}
	if got := AskModel(dir); got != "" {
		t.Errorf("cleared: AskModel = %q", got)
	}
}
