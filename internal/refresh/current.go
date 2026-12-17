package refresh

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

var (
	currentOnce  sync.Once
	currentItems map[string]string
)

// AllProviders is every agent cerne can connect.
var AllProviders = append([]hooks.Provider{hooks.ProviderClaude}, hooks.AgentProviders()...)

// InstallAll writes every agent's hooks and guide into dir, the folders the
// providers detect included.
func InstallAll(dir string) error {
	for _, d := range []string{".cursor", ".codex", ".gemini", filepath.Join(".github", "skills"), ".factory"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return err
		}
	}
	if _, err := hooks.Install(dir, AllProviders...); err != nil {
		return err
	}
	_, err := skills.Install(dir, AllProviders[1:]...)
	return err
}

// Current is what this build writes, every agent included: it installs into a
// scratch folder and reads it back, so there is no second list to keep.
func Current() map[string]string {
	currentOnce.Do(func() {
		dir, err := os.MkdirTemp("", "cerne-current-*")
		if err != nil {
			return
		}
		defer os.RemoveAll(dir)
		if InstallAll(dir) == nil {
			currentItems = Collect(dir)
		}
	})
	return currentItems
}

var (
	copilotOnlyOnce  sync.Once
	copilotOnlyItems map[string]string
)

// CurrentCopilotOnly is what this build writes for Copilot in a project
// without Claude Code: the guide in .github/skills and the instructions
// pointing there. Current() has Claude Code, so it holds the other variant
// (F-0630).
func CurrentCopilotOnly() map[string]string {
	copilotOnlyOnce.Do(func() {
		dir, err := os.MkdirTemp("", "cerne-current-copilot-*")
		if err != nil {
			return
		}
		defer os.RemoveAll(dir)
		if _, err := hooks.Install(dir, hooks.ProviderCopilot); err != nil {
			return
		}
		if _, err := skills.InstallProviders(dir, hooks.ProviderCopilot); err != nil {
			return
		}
		copilotOnlyItems = Collect(dir)
	})
	return copilotOnlyItems
}
