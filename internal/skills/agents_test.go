package skills

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// F-0630 crit. 4
func TestInstallAgents(t *testing.T) {
	t.Run("with Claude Code", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := InstallAgents(dir, hooks.ProviderClaude, hooks.ProviderCursor); err != nil {
			t.Fatal(err)
		}
		if !exists(dir, ".claude/skills/cerne-authoring/SKILL.md") || !exists(dir, ".cursor/skills/cerne-authoring/SKILL.md") {
			t.Error("Claude Code and Cursor were not both delivered")
		}
	})
	t.Run("without Claude Code nothing is born under .claude", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := InstallAgents(dir, hooks.ProviderCopilot, hooks.ProviderCursor); err != nil {
			t.Fatal(err)
		}
		if exists(dir, ".claude") {
			t.Error(".claude was created")
		}
		if !exists(dir, ".github/skills/cerne-authoring/SKILL.md") || !exists(dir, ".cursor/skills/cerne-authoring/SKILL.md") {
			t.Error("Copilot and Cursor were not both delivered")
		}
	})
}
