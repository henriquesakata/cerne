package skills

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// F-0758 crit. 1
func TestAllShipsOnlyAuthoring(t *testing.T) {
	var got []string
	for _, s := range All() {
		got = append(got, s.Name)
	}
	if len(got) != 1 || got[0] != guideName {
		t.Errorf("All() = %v, want only %s", got, guideName)
	}
	if _, ok := Read("cerne-self-learning/SKILL.md"); ok {
		t.Error("cerne-self-learning is still embedded")
	}
}

// F-0758 crit. 1
func TestInstallWritesNoSelfLearning(t *testing.T) {
	for p, root := range map[hooks.Provider]string{
		hooks.ProviderClaude:  ".claude/skills",
		hooks.ProviderCursor:  ".cursor/skills",
		hooks.ProviderCodex:   ".agents/skills",
		hooks.ProviderGemini:  ".gemini/skills",
		hooks.ProviderCopilot: ".github/skills",
		hooks.ProviderDroid:   ".agents/skills",
	} {
		t.Run(string(p), func(t *testing.T) {
			dir := t.TempDir()
			install := InstallProviders
			if p == hooks.ProviderClaude {
				install = Install // Claude Code's tree is Install's, not a provider's
			}
			if _, err := install(dir, p); err != nil {
				t.Fatal(err)
			}
			if !exists(dir, root+"/cerne-authoring/SKILL.md") {
				t.Errorf("%s got no guide in %s", p, root)
			}
			if exists(dir, root+"/cerne-self-learning") {
				t.Errorf("%s got cerne-self-learning in %s", p, root)
			}
		})
	}
}
