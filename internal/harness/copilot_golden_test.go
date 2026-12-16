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
// consumersFor.
// F-0624 crit. 11
func TestClaudeCursorCoverageGolden(t *testing.T) {
	inv := Inspect(claudeCursorFixture(t))
	got := map[string]ProviderCoverage{}
	for _, c := range inv.Coverage {
		if c.Provider == "claude" || c.Provider == "cursor" {
			got[c.Provider] = c
		}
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
