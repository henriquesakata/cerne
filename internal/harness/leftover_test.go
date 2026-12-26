package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

var oldSkillDirs = []string{".claude/skills/cerne-self-learning", ".cursor/skills/cerne-self-learning", ".github/skills/cerne-self-learning"}

func oldSkillItems(t *testing.T, proj string) map[string]Item {
	t.Helper()
	out := map[string]Item{}
	for _, c := range Inspect(Options{ProjDir: proj}).Classes {
		for _, it := range c.Items {
			if !strings.Contains(filepath.ToSlash(it.Path), "cerne-self-learning") {
				continue
			}
			if _, dup := out[filepath.ToSlash(it.Path)]; dup || it.Class != "skills" {
				t.Errorf("repeated or misplaced row: %+v", it)
			}
			out[filepath.ToSlash(it.Path)] = it
		}
	}
	return out
}

func threeAgents(t *testing.T, body []byte) string {
	t.Helper()
	proj := t.TempDir()
	if _, err := skills.Install(proj, hooks.ProviderCursor, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	for _, d := range oldSkillDirs {
		dir := filepath.Join(proj, filepath.FromSlash(d))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return proj
}

// F-0758 crit. 7: a kept folder is a leftover, one row each, with the reason and
// the command, and never a problem to repair.
func TestHarnessShowsKeptLeftover(t *testing.T) {
	items := oldSkillItems(t, threeAgents(t, []byte("mine\n")))
	if len(items) != 3 {
		t.Fatalf("rows = %+v, want one per folder", items)
	}
	for _, d := range oldSkillDirs {
		it := items[d]
		if it.Name != "cerne-self-learning" || it.State != StateLeftover || needsRepair(it) ||
			it.Detail != "merged into cerne-authoring; kept: SKILL.md is not a version cerne published" || it.Fix != "rm -r "+d || len(it.Consumers) == 0 {
			t.Errorf("%s = %+v", d, it)
		}
	}
}

// F-0758 crit. 7: a folder that may go is named with the command that removes
// it, and after that command nothing about it is left.
func TestHarnessCleanAfterRemoval(t *testing.T) {
	old, err := os.ReadFile("../skills/testdata/skill-before-f0758.md")
	if err != nil {
		t.Fatal(err)
	}
	proj := threeAgents(t, old)
	for d, it := range oldSkillItems(t, proj) {
		if it.State != StateLeftover || it.Fix != "cerne skill install" {
			t.Errorf("%s = %+v", d, it)
		}
	}
	if _, err := skills.Install(proj, hooks.ProviderCursor, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	inv := Inspect(Options{ProjDir: proj})
	if left := oldSkillItems(t, proj); len(left) != 0 {
		t.Errorf("rows after removal: %+v", left)
	}
	for _, c := range inv.Classes {
		for _, it := range c.Items {
			if c.Name == "skills" && (it.State == StateMissing || it.State == StateDivergent) {
				t.Errorf("after removal: %+v", it)
			}
		}
	}
}
