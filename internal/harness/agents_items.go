package harness

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// agentItems lists the agent profiles Claude Code and Copilot read (F-0624):
// .claude/agents and ~/.claude/agents, .github/agents and <CopilotHome>/agents.
// Names and paths only — a profile's frontmatter (model, tools, prompt) is
// never opened.
func agentItems(opts Options) []Item {
	var items []Item
	add := func(dir, origin string, outside bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var files []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				files = append(files, e.Name())
			}
		}
		sort.Strings(files)
		for _, f := range files {
			name := strings.TrimSuffix(strings.TrimSuffix(f, ".md"), ".agent")
			path := filepath.Join(dir, f)
			if !outside {
				path, _ = filepath.Rel(opts.ProjDir, path)
			}
			items = append(items, Item{
				Class: "agents", Name: name, Path: path,
				Origin: origin, State: StateConfigured, OutsideRepo: outside,
			})
		}
	}
	add(filepath.Join(opts.ProjDir, ".claude", "agents"), OriginProject, false)
	if opts.Home != "" {
		add(filepath.Join(opts.Home, ".claude", "agents"), OriginUser, true)
	}
	add(filepath.Join(opts.ProjDir, ".github", "agents"), OriginCopilotProject, false)
	if opts.CopilotHome != "" {
		add(filepath.Join(opts.CopilotHome, "agents"), OriginCopilotUser, true)
	}
	return items
}
