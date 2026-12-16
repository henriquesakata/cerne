package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// TestGuideShowsDegradedCopilotRows (F-0444 crit. 4): the first section the
// guide returns for a Copilot question names every capability the parity
// matrix marks degraded for Copilot, and says what is verified.
func TestGuideShowsDegradedCopilotRows(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "what is degraded or unverified when cerne runs on GitHub Copilot", 3)
	if len(got) == 0 || !strings.Contains(got[0].Title, "degraded or unverified") {
		t.Fatalf("first section is not the Copilot degradation answer: %+v", got)
	}
	text := got[0].Text
	n := 0
	for _, r := range hooks.ParityRows() {
		if d, _ := r.Degraded(hooks.ProviderCopilot); d {
			n++
			if !strings.Contains(text, r.Capability) {
				t.Errorf("degraded row %q missing from the guide answer:\n%s", r.Capability, text)
			}
		}
	}
	// F-0625 crit. 14: the stop, compaction, prompt, subagent and double-run
	// rows left the degraded list; the author and wake rows remain.
	if n < 2 {
		t.Fatalf("expected the author and wake rows degraded, got %d", n)
	}
	for _, want := range []string{"Copilot CLI 1.0.112", "VS Code", "rewrit", "verified live on Copilot CLI 1.0.128"} {
		if !strings.Contains(text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}

// TestGuideAnswersCopilotEndOfTurn (F-0625 crit. 15): the question an agent
// asks when Copilot shows no closeout reminder finds the Copilot hooks entry
// first.
func TestGuideAnswersCopilotEndOfTurn(t *testing.T) {
	// F-0625 crit. 15
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "why does my Copilot session not get cerne's end-of-turn reminder?", 1)
	if len(got) == 0 || !strings.Contains(got[0].Title, "end-of-turn reminder") || !strings.Contains(got[0].Text, "stop_hook_active") {
		t.Fatalf("rank 1 is not the Copilot end-of-turn entry: %+v", got)
	}
}
