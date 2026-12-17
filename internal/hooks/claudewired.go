package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// ClaudeWired reports whether the project's .claude/settings.json wires a
// cerne hook (F-0630): the committed sign that Claude Code is connected, even
// in a worktree that has no .claude/skills yet.
func ClaudeWired(projDir string) bool {
	raw, err := os.ReadFile(filepath.Join(projDir, ".claude", "settings.json"))
	if err != nil {
		return false
	}
	var s struct {
		Hooks map[string][]any `json:"hooks"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return false
	}
	for _, entries := range s.Hooks {
		if scriptWired(entries, "cerne hook") || scriptWired(entries, ".claude/hooks/cerne-") {
			return true
		}
	}
	return false
}
