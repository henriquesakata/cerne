package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// F-0630 crit. 2
func TestDefaultProviders(t *testing.T) {
	tests := []struct {
		name string
		dirs []string
		want []Provider
	}{
		{"nothing", nil, []Provider{ProviderClaude}},
		{".claude", []string{".claude"}, []Provider{ProviderClaude}},
		{".claude and copilot", []string{".claude", ".github/hooks"}, []Provider{ProviderClaude, ProviderCopilot}},
		{"copilot only", []string{".github/hooks"}, []Provider{ProviderCopilot}},
		{"cursor only", []string{".cursor"}, []Provider{ProviderCursor}},
		{"cursor and codex", []string{".cursor", ".codex"}, []Provider{ProviderCursor, ProviderCodex}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, d := range tt.dirs {
				if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if got := DefaultProviders(dir); !slices.Equal(got, tt.want) {
				t.Fatalf("DefaultProviders = %v, want %v", got, tt.want)
			}
		})
	}
}
