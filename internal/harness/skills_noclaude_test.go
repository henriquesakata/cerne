package harness

import (
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// B-0173: skills.Stale no longer names Claude Code's absent copies in a
// project of Codex alone; their rows must still read missing, never ok.
func TestSkillItemsCodexOnlyClaudeCopiesStayMissing(t *testing.T) {
	proj := t.TempDir()
	if _, err := hooks.Install(proj, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.InstallAgents(proj, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if got := skills.Stale(proj); len(got) != 0 {
		t.Errorf("Stale on a fresh install = %v, want none", got)
	}
	rows := 0
	for _, it := range skillItems(Options{ProjDir: proj}, layerSet{}) {
		if filepath.ToSlash(it.Path) != ".claude/skills/"+it.Name+"/SKILL.md" {
			continue
		}
		rows++
		if it.State != StateMissing || it.Fix != "cerne skill install --provider claude" {
			t.Errorf("%s = %+v, want missing", it.Name, it)
		}
	}
	if rows != len(skills.All()) {
		t.Errorf("%d rows under .claude/skills, want %d", rows, len(skills.All()))
	}
}
