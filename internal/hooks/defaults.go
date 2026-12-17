package hooks

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/project"
)

// DefaultProviders is the agent set a command uses when no --provider names
// one (F-0630): every agent detected in the project, with Claude Code first
// when .claude/ is there, claude is on PATH, or nothing at all is detected. A project that
// never had Claude Code does not get it.
func DefaultProviders(projDir string) []Provider {
	found := DetectProviders(projDir)
	// claude on PATH counts as it does for init, so the commands agree.
	onPath := slices.Contains(project.FoundSubscriptionCLIs(), "claude")
	if fi, err := os.Stat(filepath.Join(projDir, ".claude")); (err == nil && fi.IsDir()) || onPath || len(found) == 0 {
		return append([]Provider{ProviderClaude}, found...)
	}
	return found
}
