package harness

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// TestCopilotCoverageMirrorsRepo rebuilds the shape of this repo — 42 project
// skills, 4 user skills, CLAUDE.md in both places, the three Claude settings
// layers, 5 enabled plugins, ~/.claude.json, ~/.cursor/hooks.json and the
// Copilot install in .github/ — and expects Copilot's item gaps to be exactly
// the user layer of Claude, none of them a project or local item.
// F-0624 crit. 10
func TestCopilotCoverageMirrorsRepo(t *testing.T) {
	proj, home := t.TempDir(), t.TempDir()
	for i := 0; i < 42; i++ {
		writeFile(t, filepath.Join(proj, ".claude", "skills", fmt.Sprintf("s%02d", i), "SKILL.md"), "# s\n")
	}
	for _, n := range []string{"u1", "u2", "u3", "u4"} {
		writeFile(t, filepath.Join(home, ".claude", "skills", n, "SKILL.md"), "# u\n")
	}
	writeFile(t, filepath.Join(proj, "CLAUDE.md"), "# project\n")
	writeFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "# user\n")
	writeFile(t, filepath.Join(proj, ".claude", "settings.json"), settingsWiring("x.sh"))
	writeFile(t, filepath.Join(proj, ".claude", "hooks", "x.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(proj, ".claude", "settings.local.json"), `{}`)
	writeFile(t, filepath.Join(home, ".claude", "settings.json"),
		`{"enabledPlugins":{"p1@m":true,"p2@m":true,"p3@m":true,"p4@m":true,"p5@m":true}}`)
	writeFile(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), `{"plugins":{}}`)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{}}`)
	writeFile(t, filepath.Join(home, ".cursor", "hooks.json"), `{"hooks":{}}`)
	if _, err := hooks.Install(proj, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Install(proj, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}

	inv := Inspect(Options{ProjDir: proj, Home: home, CopilotHome: filepath.Join(home, ".copilot")})
	var got []string
	for _, g := range coverageOf(t, inv, "copilot").Gaps {
		if g.Class != "providers" {
			if g.Kind != StateDegraded {
				t.Errorf("gap %s is %s, want degraded", g.Name, g.Kind)
			}
			got = append(got, g.Class+":"+g.Name)
		}
	}
	sort.Strings(got)
	want := []string{
		"config:.claude.json", "config:hooks.json", "config:installed_plugins.json", "config:settings.json",
		"context:~/.claude/CLAUDE.md",
		"plugins:p1@m", "plugins:p2@m", "plugins:p3@m", "plugins:p4@m", "plugins:p5@m",
		"skills:u1", "skills:u2", "skills:u3", "skills:u4",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("copilot item gaps =\n%v\nwant the 14 user-layer ones\n%v", got, want)
	}
}
