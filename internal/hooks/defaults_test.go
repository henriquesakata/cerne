package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0630 crit. 2
func TestDefaultProviders(t *testing.T) {
	old := project.FoundSubscriptionCLIs // this machine's PATH must not decide
	project.FoundSubscriptionCLIs = func() []string { return nil }
	t.Cleanup(func() { project.FoundSubscriptionCLIs = old })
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

// F-0630 crit. 4: claude on PATH puts Claude Code in the set, as init does.
func TestDefaultProvidersClaudeOnPath(t *testing.T) {
	old := project.FoundSubscriptionCLIs
	project.FoundSubscriptionCLIs = func() []string { return []string{"claude"} }
	t.Cleanup(func() { project.FoundSubscriptionCLIs = old })
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := []Provider{ProviderClaude, ProviderCopilot}
	if got := DefaultProviders(dir); !slices.Equal(got, want) {
		t.Fatalf("DefaultProviders = %v, want %v", got, want)
	}
}
