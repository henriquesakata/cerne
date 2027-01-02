package guide

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/skills"
)

// F-0834 crit. 2: the seventh point of the spec review leads to the new
// section, which stops at once on a card that opens no door.
func TestGuideSpecReviewLeadsToTheSecurityReview(t *testing.T) {
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	spec := Search(corpus, "spec review", 1)[0]
	if spec.Title != "Spec review" || strings.HasSuffix(spec.Text, "…") {
		t.Fatalf("spec review not first and whole: %+v", spec)
	}
	if !strings.Contains(spec.Text, "\n7. Security: `cerne guide \"security review\"`.\n") {
		t.Errorf("no seventh point:\n%s", spec.Text)
	}
	first, _, _ := strings.Cut(Search(corpus, "security review", 1)[0].Text, "\n")
	for _, want := range []string{"Only for", "takes outside data", "decides who may act", "holds a secret or deletes", "any other, stop here."} {
		if !strings.Contains(first, want) {
			t.Errorf("the first sentence lacks %q:\n%s", want, first)
		}
	}
}

// F-0834 crit. 3, 4: "security review" answers with the new section first and
// whole: five questions, and no finding without its path.
func TestGuideExplainsTheSecurityReview(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "security review", 1)
	if len(got) == 0 || got[0].Title != "Security review" {
		t.Fatalf("rank 1 is not the entry: %+v", got)
	}
	if strings.HasSuffix(got[0].Text, "…") {
		t.Errorf("the guide cuts the section at %d characters", maxText)
	}
	for _, want := range []string{
		"1. Who writes each value it trusts?", "a model's answer are all outside data, whatever channel brings them",
		"2. Who may do this, and is it checked on every path: each route, command, alias, flag and background job?",
		"3. Where does a secret or personal data end up: log, error, file, URL, command line, a third party?",
		"4. What is deleted or overwritten, and can someone swap the target (a symlink, `..`, a name they choose)?",
		"5. How would someone misuse it on purpose? Is there a criterion, and a test, for the refusal?",
		"A finding names who attacks, where they get in and what they gain.",
		"Without that path it is not a finding: do not list generic advice.",
		"In a spec, an open door with no criterion for the refusal is a finding.",
	} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}

// F-0834 crit. 5: the answer about the bundle names security among what the
// critic attacks besides the criteria.
func TestGuideSaysTheBundleAsksForSecurity(t *testing.T) {
	text := Search(Corpus(&cobra.Command{Use: "cerne"}), "what goes into the critic's bundle", 1)[0].Text
	_, list, ok := strings.Cut(text, "what else to attack (")
	list, _, _ = strings.Cut(list, ");")
	if !ok || !strings.Contains(list, "security when the diff takes outside data, decides who may act, holds a secret or deletes") {
		t.Errorf("the list of what else to attack lacks security:\n%s", text)
	}
}

// F-0834 crit. 6: this repository's reviewer has its own list for a spec.
func TestCodeReviewerSpecModeAsksForSecurity(t *testing.T) {
	b, err := os.ReadFile("../../.claude/agents/code-reviewer.md")
	if err != nil {
		t.Fatal(err)
	}
	_, mode, _ := strings.Cut(string(b), "\n## Spec review mode")
	mode, _, _ = strings.Cut(mode, "\n## ")
	if !strings.Contains(mode, "\n6. Security: `cerne guide \"security review\"`.\n") {
		t.Errorf("spec review mode lacks the security point:\n%s", mode)
	}
}

// F-0834 crit. 7: none of it is in SKILL.md, which a session reads at once. The
// budget tests hold what every session receives at the start.
func TestSecurityReviewStaysOutOfTheSkill(t *testing.T) {
	for _, sk := range skills.All() {
		if text := strings.ToLower(sk.Content); strings.Contains(text, "security review") || strings.Contains(text, "who attacks") {
			t.Errorf("%s/%s carries the new text", sk.Name, sk.RelPath)
		}
	}
}
