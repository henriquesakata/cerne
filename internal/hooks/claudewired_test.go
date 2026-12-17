package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0630 crit. 4
func TestClaudeWired(t *testing.T) {
	tests := []struct {
		name     string
		settings string // "" = no file
		want     bool
	}{
		{"hook cerne command", `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"cerne hook session-context"}]}]}}`, true},
		{"cerne script", `{"hooks":{"PostToolUse":[{"hooks":[{"type":"command","command":"sh .claude/hooks/cerne-register-reminder.sh"}]}]}}`, true},
		{"other commands only", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`, false},
		{"no file", "", false},
		{"invalid json", `{not json`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.settings != "" {
				if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(tt.settings), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := ClaudeWired(dir); got != tt.want {
				t.Fatalf("ClaudeWired = %v, want %v", got, tt.want)
			}
		})
	}
}
