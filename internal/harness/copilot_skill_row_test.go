package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// F-0630 crit. 7
func TestCopilotSkillRowFollowsDestination(t *testing.T) {
	t.Run("claude connected: the row reads .claude/skills", func(t *testing.T) {
		proj := t.TempDir()
		if _, err := hooks.Install(proj, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if _, err := skills.Install(proj, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		row, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", "copilot: skill")
		if !ok || row.Path != ".claude/skills/cerne-authoring/SKILL.md" || row.State != StateOK {
			t.Fatalf("row = %+v (found %v)", row, ok)
		}
		if err := os.Remove(filepath.Join(proj, ".claude", "skills", "cerne-authoring", "SKILL.md")); err != nil {
			t.Fatal(err)
		}
		row, _ = findItem(Inspect(Options{ProjDir: proj}), "providers", "copilot: skill")
		if row.State != StateMissing {
			t.Fatalf("row state = %q, want missing", row.State)
		}
	})
	t.Run("copilot only: the row reads .github/skills, listed once", func(t *testing.T) {
		proj := t.TempDir()
		if _, err := skills.InstallProviders(proj, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		inv := Inspect(Options{ProjDir: proj})
		row, ok := findItem(inv, "providers", "copilot: skill")
		if !ok || row.Path != ".github/skills/cerne-authoring/SKILL.md" || row.State != StateOK {
			t.Fatalf("row = %+v (found %v)", row, ok)
		}
		seen := map[string]int{}
		for _, c := range inv.Classes {
			if c.Name != "skills" {
				continue
			}
			for _, it := range c.Items {
				seen[it.Name]++
			}
		}
		for name, n := range seen {
			if n != 1 {
				t.Errorf("skill %q listed %d times", name, n)
			}
		}
		if seen["cerne-authoring"] != 1 {
			t.Errorf("cerne-authoring listed %d times", seen["cerne-authoring"])
		}
	})
}
