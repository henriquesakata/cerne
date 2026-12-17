package hooks

import (
	"os"
	"path/filepath"
)

// DefaultProviders is the agent set a command uses when no --provider names
// one (F-0630): every agent detected in the project, with Claude Code first
// when .claude/ is there or when nothing at all is detected. A project that
// never had Claude Code does not get it.
func DefaultProviders(projDir string) []Provider {
	found := DetectProviders(projDir)
	if fi, err := os.Stat(filepath.Join(projDir, ".claude")); (err == nil && fi.IsDir()) || len(found) == 0 {
		return append([]Provider{ProviderClaude}, found...)
	}
	return found
}
