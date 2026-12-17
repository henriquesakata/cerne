package skills

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// F-0630 crit. 7
func TestStaleCopilotAbsent(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  []string
		not   []string
	}{
		{"cursor only with copilot, empty destination", func(t *testing.T, dir string) {
			writeAt(t, dir, ".cursor/x", "x")
			writeAt(t, dir, ".github/hooks/cerne.json", "{}")
			if _, err := InstallProviders(dir, hooks.ProviderCursor); err != nil {
				t.Fatal(err)
			}
		}, []string{"cerne-authoring (copilot)", "cerne-self-learning (copilot)"}, nil},
		{"claude and copilot share the folder", func(t *testing.T, dir string) {
			writeAt(t, dir, ".github/hooks/cerne.json", "{}")
			if _, err := Install(dir, hooks.ProviderCopilot); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(filepath.Join(dir, ".claude/skills/cerne-authoring")); err != nil {
				t.Fatal(err)
			}
		}, []string{"cerne-authoring"}, []string{"cerne-authoring (copilot)"}},
		{"copilot only, empty folder", func(t *testing.T, dir string) {
			writeAt(t, dir, ".github/hooks/cerne.json", "{}")
			if err := os.MkdirAll(filepath.Join(dir, ".github/skills"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, []string{"cerne-authoring"}, []string{"cerne-authoring (copilot)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			tt.setup(t, dir)
			got := Stale(dir)
			for _, w := range tt.want {
				if !slices.Contains(got, w) {
					t.Errorf("Stale = %v, missing %q", got, w)
				}
			}
			for _, n := range tt.not {
				if slices.Contains(got, n) {
					t.Errorf("Stale = %v, must not hold %q", got, n)
				}
			}
		})
	}
}

// F-0630 crit. 7
func TestGuideStateFollowsCopilotDir(t *testing.T) {
	dir := t.TempDir()
	writeAt(t, dir, ".claude/settings.json", wiredSettings)
	if got := GuideState(dir, hooks.ProviderCopilot); got != hooks.FileMissing {
		t.Fatalf("empty destination = %q", got)
	}
	writeAt(t, dir, ".github/skills/cerne-authoring/SKILL.md", authoring(t))
	if got := GuideState(dir, hooks.ProviderCopilot); got != hooks.FileMissing {
		t.Fatalf("the .github copy must not count while Copilot reads .claude/skills: %q", got)
	}
	if _, err := InstallProviders(dir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if got := GuideState(dir, hooks.ProviderCopilot); got != hooks.FileOK {
		t.Fatalf("installed = %q", got)
	}
	if got := CopilotGuidePath(dir); got != ".claude/skills/cerne-authoring/SKILL.md" {
		t.Fatalf("CopilotGuidePath = %q", got)
	}
	// Other agents keep reading their own folder.
	writeAt(t, dir, ".cursor/skills/cerne-authoring/SKILL.md", "old")
	if got := GuideState(dir, hooks.ProviderCursor); got != hooks.FileDivergent {
		t.Fatalf("cursor = %q", got)
	}
}
