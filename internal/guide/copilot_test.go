package guide

import (
	"os"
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

// TestGuideAnswersCopilotWake (F-0640 crit. 10): the question an agent asks
// about waking an idle Copilot session finds the wake entry at rank 1, and it
// names the file, the gates, the reason code and the cost.
func TestGuideAnswersCopilotWake(t *testing.T) {
	// F-0640 crit. 10
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "wake an idle copilot session with a message", 1)
	if len(got) == 0 || got[0].Title != "How does a channel message wake an idle Copilot session?" {
		t.Fatalf("rank 1 is not the Copilot wake entry: %+v", got)
	}
	for _, want := range []string{"extension.mjs", "--experimental", "Yes, and always allow", "no_extension", "premium request", "--allow-all-tools"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("wake entry lacks %q:\n%s", want, got[0].Text)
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

// TestGuideAnswersCopilotAuthor (F-0628 crit. 15): asked which model is
// recorded when a Copilot agent writes, the guide answers with the Copilot
// author entry first, and the "Written by unknown" entry names the session
// variable Copilot sets on its agent shell.
func TestGuideAnswersCopilotAuthor(t *testing.T) {
	// F-0628 crit. 15
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	got := Search(corpus, "which model is recorded when a Copilot agent writes a spec", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Who is recorded as the author of a document written in GitHub Copilot") {
		t.Fatalf("rank 1 is not the Copilot author entry: %+v", got)
	}
	for _, e := range corpus {
		if strings.HasPrefix(e.Title, "Why does a document footer say") {
			if !strings.Contains(e.Text, "COPILOT_AGENT_SESSION_ID") {
				t.Errorf("the Written by unknown entry lacks COPILOT_AGENT_SESSION_ID:\n%s", e.Text)
			}
			return
		}
	}
	t.Fatal("no Written by unknown entry in the corpus")
}

// TestGuideAnswersCopilotPlugin (F-0626 crit. 13): asked how to get cerne's
// hooks and skills in Copilot without a per-repository install, the guide
// answers with the Copilot plugin entry first, naming both install paths; the
// how-to and the reference both carry the plugin section.
func TestGuideAnswersCopilotCloud(t *testing.T) {
	// F-0627 crit. 13
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "how do I give the Copilot cloud agent the cerne binary and the project docs?", 1)
	if len(got) == 0 || !strings.Contains(got[0].Title, "Copilot cloud agent") {
		t.Fatalf("rank 1 is not the Copilot cloud agent entry: %+v", got)
	}
	for _, want := range []string{"--cloud", "copilot-setup-steps.yml", "CERNE_DOCS_DEPLOY_KEY"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
	for _, doc := range []string{"../../docs/how-to/connect-agents.md", "../../docs/reference/agent-integrations.md"} {
		b, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "--provider copilot --cloud") {
			t.Errorf("%s does not give the --cloud flow", doc)
		}
	}
}

func TestGuideAnswersCopilotPlugin(t *testing.T) {
	// F-0626 crit. 13
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "how do I get cerne's hooks and skills in Copilot without installing them in every repository?", 1)
	if len(got) == 0 || !strings.Contains(got[0].Title, "Copilot plugin") {
		t.Fatalf("rank 1 is not the Copilot plugin entry: %+v", got)
	}
	for _, want := range []string{"copilot plugin marketplace add", "Chat: Install Plugin from Source"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
	for _, doc := range []string{"../../docs/how-to/connect-agents.md", "../../docs/reference/agent-integrations.md"} {
		b, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "## GitHub Copilot plugin") {
			t.Errorf("%s has no GitHub Copilot plugin section", doc)
		}
	}
}

// TestGuideAnswersCopilotPremium (F-0629 crit. 15): the question about premium
// requests finds the Copilot cost entry first, and the entry about a missing
// stamp line names Copilot as read.
func TestGuideAnswersCopilotPremium(t *testing.T) { // F-0629 crit. 15
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	got := Search(corpus, "how many premium requests did a feature use in copilot", 1)
	if len(got) != 1 || got[0].Title != "How does cerne cost count a session that ran in GitHub Copilot, and what are premium requests?" {
		t.Fatalf("rank 1 is not the Copilot cost entry: %+v", got)
	}
	for _, want := range []string{"session-state/<session>/events.jsonl", "never tokens", "never money", "unverified_versions"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("entry lacks %q:\n%s", want, got[0].Text)
		}
	}
	stuck := Search(corpus, "cerne next shows no cost stamp line for a feature I worked on in Codex or another harness. Is it stuck?", 1)
	if len(stuck) != 1 || !strings.HasPrefix(stuck[0].Title, "cerne next shows no cost stamp line") || !strings.Contains(stuck[0].Text, "Copilot") {
		t.Fatalf("the stuck-stamp entry does not name Copilot: %+v", stuck)
	}
}

func TestGuideAnswersCopilotReview(t *testing.T) {
	// F-0639 crit. 9
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "make copilot review check the pr against the spec criteria", 1)
	if len(got) == 0 || !strings.Contains(got[0].Title, "Copilot code review") {
		t.Fatalf("rank 1 is not the Copilot code review entry: %+v", got)
	}
	for _, want := range []string{"excludeAgent", "cerne-review.instructions.md", "Acceptance criteria", "cerne show"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}

// TestGuideAnswersCopilotWorkReminder (F-0648 crit. 8): the question an agent
// asks about the end-of-turn work reminder in Copilot finds the work entry at
// rank 1, and the work and research entries say they apply in Copilot and
// that a reminder costs a premium request there.
func TestGuideAnswersCopilotWorkReminder(t *testing.T) {
	// F-0648 crit. 8
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	got := Search(corpus, "does cerne remind a Copilot session to open a work at the end of the turn?", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "How do I record the token cost of a research or troubleshooting") {
		t.Fatalf("rank 1 is not the work entry: %+v", got)
	}
	research := Search(corpus, "I am about to do a web research, is there an earlier research to compare with", 1)
	if len(research) == 0 {
		t.Fatal("no research entry")
	}
	for _, e := range []Section{got[0], research[0]} {
		for _, want := range []string{"Copilot", "premium request"} {
			if !strings.Contains(e.Text, want) {
				t.Errorf("%q lacks %q", e.Title, want)
			}
		}
	}
}

// TestGuideAnswersCodexUsage (F-0669): the question about Codex tokens on a
// card finds the Codex entry first, and the Copilot one keeps its rank.
func TestGuideAnswersCodexUsage(t *testing.T) { // F-0669 crit. 4
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	got := Search(corpus, "how many tokens did a codex session use on a card", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How does cerne cost count the tokens of a session that ran in Codex") {
		t.Fatalf("rank 1 is not the Codex usage entry: %+v", got)
	}
	for _, want := range []string{"rollout-<time>-<session id>.jsonl", "response_id", "never money", "unverified_versions"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("entry lacks %q:\n%s", want, got[0].Text)
		}
	}
}

// F-0707 crit. 9: the question about the end-of-turn work reminder in Codex
// finds the entry that says the three are sent there and what they cost.
func TestGuideAnswersCodexTurnReminders(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "does cerne remind a Codex session to open a work at the end of the turn?", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Does cerne remind a Codex session to open a work") {
		t.Fatalf("rank 1 is not the Codex reminders entry: %+v", got)
	}
	for _, want := range []string{"open a work", "record a research", "log the findings", "one more model step"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q:\n%s", want, got[0].Text)
		}
	}
}
