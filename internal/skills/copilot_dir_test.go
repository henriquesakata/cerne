package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

const wiredSettings = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"cerne hook session-context"}]}]}}`

func writeAt(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(dir, rel string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil
}

// F-0630 crit. 4
func TestCopilotDir(t *testing.T) {
	tests := []struct {
		name     string
		skills   bool
		settings string
		empty    bool // .claude/ exists but empty
		want     string
	}{
		{"claude skills present", true, "", false, ".claude/skills"},
		{"settings wired, no skills", false, wiredSettings, false, ".claude/skills"},
		{"neither", false, "", false, ".github/skills"},
		{"empty .claude", false, "", true, ".github/skills"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.skills {
				writeAt(t, dir, ".claude/skills/x/SKILL.md", "x")
			}
			if tt.settings != "" {
				writeAt(t, dir, ".claude/settings.json", tt.settings)
			}
			if tt.empty {
				if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if got, want := CopilotDir(dir), filepath.Join(dir, filepath.FromSlash(tt.want)); got != want {
				t.Fatalf("CopilotDir = %q, want %q", got, want)
			}
		})
	}
}

// F-0630 crit. 4
func TestCopilotSkillsSingleDestination(t *testing.T) {
	setAll := func(t *testing.T, dir string, rel string) {
		t.Helper()
		for _, s := range installed(dir) {
			if !exists(dir, rel+"/"+s.Name+"/SKILL.md") {
				t.Errorf("%s/%s/SKILL.md missing", rel, s.Name)
			}
		}
	}
	t.Run("claude connected: one set in .claude/skills", func(t *testing.T) {
		dir := t.TempDir()
		writeAt(t, dir, ".claude/settings.json", wiredSettings)
		writeAt(t, dir, ".github/hooks/cerne.json", "{}")
		if _, err := Install(dir, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		setAll(t, dir, ".claude/skills")
		if exists(dir, ".github/skills") {
			t.Error(".github/skills must stay absent")
		}
		ins := read(t, filepath.Join(dir, ".github/instructions/cerne.instructions.md"))
		if !strings.Contains(ins, "`.claude/skills/cerne-authoring/SKILL.md`") {
			t.Errorf("instructions do not point to .claude/skills:\n%s", ins)
		}
	})
	t.Run("copilot only: whole set in .github/skills", func(t *testing.T) {
		dir := t.TempDir()
		if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
			t.Fatal(err)
		}
		if err := project.SetSuperpowersSkills(dir, true); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallProviders(dir, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		setAll(t, dir, ".github/skills")
		for _, n := range []string{"cerne-authoring", "cerne-brainstorming", "cerne-writing-plans"} {
			if !exists(dir, ".github/skills/"+n+"/SKILL.md") {
				t.Errorf("%s missing", n)
			}
		}
		if !exists(dir, ".github/skills/cerne-authoring/reference/gauntlet.md") {
			t.Error("reference files missing")
		}
		if exists(dir, ".claude") {
			t.Error(".claude must stay absent")
		}
		ins := read(t, filepath.Join(dir, ".github/instructions/cerne.instructions.md"))
		if !strings.Contains(ins, "`.github/skills/cerne-authoring/SKILL.md`") {
			t.Errorf("instructions do not point to .github/skills:\n%s", ins)
		}
	})
	t.Run("new worktree: set goes to .claude/skills, edited copy kept", func(t *testing.T) {
		dir := t.TempDir()
		writeAt(t, dir, ".claude/settings.json", wiredSettings)
		writeAt(t, dir, ".claude/skills/cerne-authoring/SKILL.md", "edited locally")
		if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
			t.Fatal(err)
		}
		if err := project.SetSuperpowersSkills(dir, true); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallProviders(dir, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if got := read(t, filepath.Join(dir, ".claude/skills/cerne-authoring/SKILL.md")); got != "edited locally" {
			t.Errorf("a renewal for Copilot rewrote Claude's copy: %q", got)
		}
		if !exists(dir, ".claude/skills/cerne-brainstorming/SKILL.md") {
			t.Error("the absent skill was not created")
		}
		if exists(dir, ".github/skills") {
			t.Error(".github/skills must stay absent")
		}
	})
	t.Run("InstallExcept honours the skip list", func(t *testing.T) {
		dir := t.TempDir()
		writeAt(t, dir, ".claude/settings.json", wiredSettings)
		if _, err := InstallExcept(dir, []string{".claude/skills/" + guideName}, hooks.ProviderClaude, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if exists(dir, ".claude/skills/cerne-authoring") {
			t.Error("a tracked skill was written by the Copilot delivery")
		}
	})
}
