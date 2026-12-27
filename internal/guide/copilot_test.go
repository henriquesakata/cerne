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
	// rows left the degraded list; F-0628 crit. 14: the author row left.
	// F-0640 crit. 8: the wake row left too; F-0648 crit. 7: the three
	// end-of-turn reminder rows, verified live, leave it, so none is degraded.
	if n != 0 {
		t.Fatalf("expected no degraded Copilot row, got %d", n)
	}
	for _, want := range []string{"Copilot CLI 1.0.128", "VS Code", "rewrit", "verified live on Copilot CLI 1.0.128", "end-of-turn work, research and findings reminders were verified live on Copilot CLI 1.0.127, 2026-12-18 and app 1.8.0"} {
		if !strings.Contains(text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
