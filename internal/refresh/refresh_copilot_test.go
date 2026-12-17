package refresh

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// F-0630 crit. 7: what this build installs for Copilot is current, whether
// Claude Code is connected (the guide in .claude/skills) or not (.github/skills),
// never a renewal and never an unknown edit.
func TestClassifyCopilotOnlyIsCurrent(t *testing.T) {
	t.Run("copilot only", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := hooks.Install(dir, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if _, err := skills.InstallProviders(dir, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if v := Classify(dir, hooks.ProviderCopilot, true); v.State != UpToDate || len(v.Differs) > 0 || len(v.Unknown) > 0 {
			t.Fatalf("verdict = %+v, want current", v)
		}
	})
	t.Run("claude and copilot", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := hooks.Install(dir, hooks.ProviderClaude, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		if _, err := skills.Install(dir, hooks.ProviderCopilot); err != nil {
			t.Fatal(err)
		}
		for _, p := range []hooks.Provider{hooks.ProviderClaude, hooks.ProviderCopilot} {
			if v := Classify(dir, p, true); v.State != UpToDate || len(v.Differs) > 0 || len(v.Unknown) > 0 {
				t.Fatalf("%s verdict = %+v, want current", p, v)
			}
		}
	})
}

// F-0630 crit. 7: the committed list holds the Copilot-only variant too.
func TestKnownCoversTheCopilotOnlyBuild(t *testing.T) {
	cur := CurrentCopilotOnly()
	if len(cur) == 0 {
		t.Fatal("the Copilot-only install read back no managed item")
	}
	if missing := missingContent(cur, known); len(missing) > 0 {
		t.Fatalf("known_contents.json lacks the Copilot-only content for %s: run `go run ./tools/knowncontents` and commit it", strings.Join(missing, ", "))
	}
}
