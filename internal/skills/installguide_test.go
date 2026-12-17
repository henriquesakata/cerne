package skills

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0630 crit. 8
func TestInstallGuideWritesOnlyWhatIsMissing(t *testing.T) {
	tests := []struct {
		p        hooks.Provider
		root     string
		wholeSet bool
	}{
		{hooks.ProviderClaude, ".claude/skills", true},
		{hooks.ProviderCopilot, ".claude/skills", true}, // the settings wire Claude Code
		{hooks.ProviderCursor, ".cursor/skills", true},
		{hooks.ProviderCodex, ".agents/skills", false},
		{hooks.ProviderGemini, ".gemini/skills", false},
		{hooks.ProviderDroid, ".agents/skills", false},
	}
	for _, tt := range tests {
		t.Run(string(tt.p), func(t *testing.T) {
			dir := t.TempDir()
			if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
				t.Fatal(err)
			}
			if err := project.SetSuperpowersSkills(dir, true); err != nil {
				t.Fatal(err)
			}
			writeAt(t, dir, ".claude/settings.json", wiredSettings)
			rel, err := InstallGuide(dir, tt.p)
			if err != nil {
				t.Fatal(err)
			}
			if want := tt.root + "/cerne-authoring/SKILL.md"; rel != want || rel != GuidePath(dir, tt.p) {
				t.Fatalf("path = %q, GuidePath = %q, want %q", rel, GuidePath(dir, tt.p), want)
			}
			for _, name := range []string{"cerne-authoring", "cerne-self-learning", "cerne-brainstorming"} {
				// codex, gemini and droid get the guide plus the chosen optional skills
				want := tt.wholeSet || name != "cerne-self-learning"
				if got := exists(dir, tt.root+"/"+name+"/SKILL.md"); got != want {
					t.Errorf("%s/%s present = %v, want %v", tt.root, name, got, want)
				}
			}
			for _, untouched := range []string{"AGENTS.md", "GEMINI.md", ".github/instructions"} {
				if exists(dir, untouched) {
					t.Errorf("%s was written", untouched)
				}
			}
			// An edited copy stays as it is; a missing one comes back.
			path := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.WriteFile(path, []byte("edited"), 0o644); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-time.Hour)
			_ = os.Chtimes(path, old, old)
			if _, err := InstallGuide(dir, tt.p); err != nil {
				t.Fatal(err)
			}
			if got := read(t, path); got != "edited" {
				t.Fatalf("an existing SKILL.md was rewritten: %q", got)
			}
		})
	}
}
