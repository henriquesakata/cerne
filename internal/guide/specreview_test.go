package guide

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// F-0785 crit. 10: "spec review" answers with the critic's text first.
func TestGuideExplainsTheSpecReview(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "spec review", 1)
	if len(got) == 0 || got[0].Title != "Spec review" {
		t.Fatalf("rank 1 is not the entry: %+v", got)
	}
	if strings.HasSuffix(got[0].Text, "…") {
		t.Errorf("the guide cuts the section at %d characters", maxText)
	}
	for _, want := range []string{
		"fresh context", "did not write the spec", "can read the code",
		"file:line", "run it and compare", "throwaway", // 1
		"measure it and report the number",                      // 2
		"testable as written", "contradict", "would still fail", // 3
		"force a design decision",                                         // 4
		"Where else this shows up", "Onde mais aparece", "tests that pin", // 5
		"first line", "one finding per line", "could not check",
		"standard or advanced", "before asking for the approval", "once",
		"cerne spec review <id> --verdict", "--spec-changed",
		"what the person asked", "nothing missing or added", // F-0810 crit. 13
		"gets the earlier findings", "Never ask another critic about the same text", "nothing needs changing", "smaller finding",
	} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}

// F-0830 crit. 1, 2: how to open the critic comes before the points to check,
// for any project and any agent.
func TestGuideSaysHowToOpenTheSpecCritic(t *testing.T) {
	text := Search(Corpus(&cobra.Command{Use: "cerne"}), "spec review", 1)[0].Text
	if strings.HasSuffix(text, "…") {
		t.Errorf("the guide cuts the section at %d characters", maxText)
	}
	before, _, _ := strings.Cut(text, "\n1. ")
	const how = "Use the project's reviewer if it sets effort; else pick model and effort, from medium."
	if !strings.Contains(before, how) {
		t.Errorf("before the first point, the answer lacks %q:\n%s", how, before)
	}
	for _, name := range []string{"code-reviewer", "sonnet", "opus", "haiku", "fable", "gpt", "gemini",
		"claude", "anthropic", "openai", "google", "codex", "copilot", "cursor"} {
		if strings.Contains(strings.ToLower(text), name) {
			t.Errorf("the answer names %q", name)
		}
	}
}

// F-0830 crit. 4: this repository's reviewer fixes its effort.
func TestCodeReviewerProfileSetsEffort(t *testing.T) {
	b, err := os.ReadFile("../../.claude/agents/code-reviewer.md")
	if err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(strings.TrimPrefix(string(b), "---\n"), "\n---\n")
	if !strings.Contains("\n"+header+"\n", "\neffort: medium\n") {
		t.Errorf("the header lacks effort: medium:\n%s", header)
	}
}

// F-0830 crit. 1: a plain question about opening the critic gets the section, or
// the entry that sends there for the agent, model and effort.
func TestGuideAnswersHowToOpenTheSpecCritic(t *testing.T) {
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	for _, q := range []string{
		"how do I open the spec critic?",
		"como abrir o crítico de spec?",
		"com que modelo e esforço rodar o crítico?",
		"qual agente roda a revisão da spec?",
	} {
		got := Search(corpus, q, 1)
		switch {
		case len(got) == 0:
			t.Errorf("%q: no answer", q)
		case got[0].Title == "Spec review":
		case !strings.HasPrefix(got[0].Title, "How do I record the spec critic round?"):
			t.Errorf("%q: first answer is %q", q, got[0].Title)
		case !strings.Contains(got[0].Text, `which agent, model and effort: `+"`"+`cerne guide "spec review"`+"`"):
			t.Errorf("%q: the entry does not lead to the section:\n%s", q, got[0].Text)
		}
	}
}
