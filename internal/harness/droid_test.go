package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

var droidItemNames = []string{"droid: hooks", "droid: skill", "droid: AGENTS.md pointer", "droid: mcp server"}

// F-0569 crit. 7: with Droid detected, the inventory lists its four install
// items — absent, divergent, ok — each with a fix, consumed by droid alone.
func TestDroidItems(t *testing.T) {
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".factory"), 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		inv := Inspect(Options{ProjDir: proj})
		for _, n := range droidItemNames {
			it, ok := findItem(inv, "providers", n)
			if !ok {
				t.Fatalf("item %q absent", n)
			}
			if it.State != want {
				t.Errorf("%s: state %q, want %q", n, it.State, want)
			}
			if want != StateOK && it.Fix == "" {
				t.Errorf("%s: no fix for a %s item", n, want)
			}
			if len(it.Consumers) != 1 || it.Consumers[0] != "droid" {
				t.Errorf("%s: consumers %v", n, it.Consumers)
			}
		}
		if it, ok := findItem(inv, "providers", "droid: Live board at session start"); !ok || it.Path != ".factory/" {
			t.Errorf("parity row of droid = %+v (found %v), want path .factory/", it, ok)
		}
	}
	check(StateMissing)

	if _, err := hooks.Install(proj, hooks.ProviderDroid); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Install(proj, hooks.ProviderDroid); err != nil {
		t.Fatal(err)
	}
	check(StateOK)

	for p, body := range map[string]string{
		".factory/settings.json":                  `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"cerne hook stop-check"}]}]}}`,
		".agents/skills/cerne-authoring/SKILL.md": "x",
		"AGENTS.md":                               "<!-- cerne:authoring-guide:begin (managed by `cerne skill install`; do not edit) -->\nold\n<!-- cerne:authoring-guide:end -->\n",
		".factory/mcp.json":                       `{"mcpServers":{"cerne":{"command":"x"}}}`,
	} {
		if err := os.WriteFile(filepath.Join(proj, filepath.FromSlash(p)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check(StateDivergent)
}
