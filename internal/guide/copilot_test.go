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

// TestGuideNamesWhatCopilotReads (F-0624 crit. 12): both questions about what
// Copilot reads land on the new entry at rank 1, and it fits the cut.
// F-0624 crit. 12
func TestGuideNamesWhatCopilotReads(t *testing.T) {
	for _, q := range []string{
		"which files of my project and home does GitHub Copilot read",
		"why does harness count a .claude/skills skill for Copilot",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Which files of my project and home does GitHub Copilot read") {
			t.Fatalf("%q: rank 1 is %+v", q, got)
		}
		for _, want := range []string{"COPILOT_HOME", ".claude/skills", "config.json"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: answer lacks %q", q, want)
			}
		}
	}
}

// TestGuideAnswersCopilotFolderTrust (F-0638 crit. 9): asked why cerne's
// hooks do not run in the Copilot app, the guide answers with the folder
// trust entry first: the cause, how to check it and the manual step.
func TestGuideAnswersCopilotFolderTrust(t *testing.T) {
	// F-0638 crit. 9
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "cerne hooks do not run in the copilot app", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why does cerne do nothing in the GitHub Copilot app") {
		t.Fatalf("rank 1 is not the Copilot folder trust entry: %+v", got)
	}
	for _, want := range []string{"trustedFolders", "cerne harness", "Always trust"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
