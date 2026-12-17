package skills

import "github.com/henriquesakata/cerne/internal/hooks"

// InstallAgents delivers the guide to exactly the given agents. Claude Code's
// .claude/skills is written only when it is among them (F-0630, F-0527): the
// split `cerne update` makes too.
func InstallAgents(projDir string, agents ...hooks.Provider) ([]Result, error) {
	var others []hooks.Provider
	claude := false
	for _, p := range agents {
		if p == hooks.ProviderClaude {
			claude = true
		} else {
			others = append(others, p)
		}
	}
	if claude {
		return Install(projDir, others...)
	}
	return InstallProviders(projDir, others...)
}
