package harness

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite internal/harness/testdata golden files")

// claudeCursorFixture is a project that uses only Claude and Cursor: no
// .github/, no Copilot home.
func claudeCursorFixture(t *testing.T) Options {
	t.Helper()
	proj, home := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(proj, "CLAUDE.md"), "# project\n")
	writeFile(t, filepath.Join(proj, "AGENTS.md"), "# agents\n")
	writeFile(t, filepath.Join(proj, ".claude", "settings.json"), settingsWiring("x.sh"))
	writeFile(t, filepath.Join(proj, ".claude", "settings.local.json"), `{}`)
	writeFile(t, filepath.Join(proj, ".claude", "hooks", "x.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(proj, ".claude", "skills", "mine", "SKILL.md"), "# mine\n")
	writeFile(t, filepath.Join(proj, ".claude", "agents", "reviewer.md"), "---\nname: reviewer\n---\n")
	writeFile(t, filepath.Join(proj, ".mcp.json"), `{"mcpServers":{"m":{"url":"https://x"}}}`)
	writeFile(t, filepath.Join(proj, ".cursor", "rules", "cerne.mdc"), "rules\n")
	writeFile(t, filepath.Join(proj, ".cursor", "hooks.json"), `{"hooks":{"stop":[{"command":"cerne hook stop"}]}}`)
	writeFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "# user\n")
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), `{"enabledPlugins":{"p@m":true}}`)
	writeFile(t, filepath.Join(home, ".claude", "skills", "personal", "SKILL.md"), "# p\n")
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"u":{"url":"https://u"}}}`)
	return Options{ProjDir: proj, Home: home}
}

// TestClaudeCursorCoverageGolden pins the claude and cursor coverage of a
// project without Copilot against a golden recorded BEFORE F-0624 touched
// consumersFor. The amended criterion 11 lets only the new agents class
// differ: its items and gaps are checked apart, then taken out.
// F-0624 crit. 11
func TestClaudeCursorCoverageGolden(t *testing.T) {
	inv := Inspect(claudeCursorFixture(t))
	agents := map[string]int{}
	for _, c := range inv.Classes {
		if c.Name != "agents" {
			continue
		}
		for _, it := range c.Items {
			for _, p := range it.Consumers {
				agents[p]++
			}
		}
	}
	if agents["claude"] != 1 || agents["copilot"] != 1 || agents["cursor"] != 0 {
		t.Errorf("agents consumers = %v, want the profile read by claude and copilot only", agents)
	}
	got := map[string]ProviderCoverage{}
	for _, c := range inv.Coverage {
		if c.Provider != "claude" && c.Provider != "cursor" {
			continue
		}
		var gaps []Gap
		agentGaps := 0
		for _, g := range c.Gaps {
			if g.Class == "agents" {
				agentGaps++
				continue
			}
			gaps = append(gaps, g)
		}
		if want := map[string]int{"claude": 0, "cursor": 1}[c.Provider]; agentGaps != want {
			t.Errorf("%s: %d agents gaps, want %d", c.Provider, agentGaps, want)
		}
		c.Gaps, c.Total = gaps, c.Total-agents[c.Provider]
		got[c.Provider] = c
	}
	raw, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "claude_cursor_coverage.golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(raw)+"\n" {
		t.Errorf("claude/cursor coverage changed.\nwant:\n%s\ngot:\n%s", want, raw)
	}
}
