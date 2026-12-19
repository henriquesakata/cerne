package skills

import (
	"os"
	"strings"
	"testing"
)

// TestCerneAuthoringDocumentsIdeas pins F-0312 crit. 13: the canonical
// authoring skill exposes the idea verbs, the rule "an idea is not a demand"
// and the on-demand policy for agents (crit. 9).
func TestCerneAuthoringDocumentsIdeas(t *testing.T) {
	c := fullAuthoring(t)
	for _, sub := range []string{
		"cerne idea new",
		"cerne idea list",
		"cerne idea show",
		"cerne show I-NNNN",
		"cerne idea drop",
		"cerne idea promote",
		"not a demand",
		"--search",
		"On demand only (agents)", // not "on demand": that one is on main already (C17)
		"never pull ideas in unasked",
	} {
		if !strings.Contains(c, sub) {
			t.Errorf("skill missing %q", sub)
		}
	}
}

// F-0510 crit. 9: the promote bullet teaches classifying the card in the same
// act — the tag and capability flags, and the refusal's way out.
func TestCerneAuthoringPromoteClassifiesInTheSameAct(t *testing.T) {
	var bullet string
	for _, line := range strings.Split(fullAuthoring(t), "\n") {
		if strings.HasPrefix(line, "- **Promote / link:**") {
			bullet = line
		}
	}
	for _, sub := range []string{"--facet", "--component", "--capability", "--allow-incomplete", "same act"} {
		if !strings.Contains(bullet, sub) {
			t.Errorf("promote bullet lacks %q:\n%s", sub, bullet)
		}
	}
}

// F-0647 crit. 15: the on-demand rule keeps its sentence and the exception —
// the related list a card's birth prints — follows it, in SKILL.md and in the
// ideas reference; the Create step of the lifecycle reference shows --link.
func TestIdeasOnDemandCarriesBirthException(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, f := range []string{"../../skills/cerne-authoring/SKILL.md", referenceDir + "/ideas-pendings.md"} {
		c := read(f)
		_, after, ok := strings.Cut(c, "never pull ideas in unasked.")
		if !ok {
			t.Fatalf("%s lost the on-demand sentence", f)
		}
		head := after[:min(len(after), 300)]
		if !strings.HasPrefix(strings.TrimSpace(after), "Exception:") || !strings.Contains(head, "candidate") ||
			!strings.Contains(head, "same problem") || !strings.Contains(head, "link only what they confirm") {
			t.Errorf("%s: the exception does not follow the sentence: %.200q", f, after)
		}
	}
	if !strings.Contains(read("../../skills/cerne-authoring/SKILL.md"), "Ideas are on demand only: never pull ideas in unasked.") {
		t.Error("SKILL.md lost the pinned sentence")
	}
	lc := read(referenceDir + "/lifecycle.md")
	if !strings.Contains(lc, "Candidate ideas and pendings") || !strings.Contains(lc, "--link") {
		t.Error("lifecycle.md Create step does not show the related block and --link")
	}
}

// F-0673 crit. 8: the authoring guide sends the agent to 'spec check --title'
// before the feature new, and the ideas exception names it.
func TestAuthoringGuideNamesSpecCheckTitle(t *testing.T) {
	const cmd = `cerne spec check --file spec.md --title "<title>"`
	for _, f := range []string{"../../skills/cerne-authoring/SKILL.md", referenceDir + "/ideas-pendings.md", referenceDir + "/lifecycle.md"} {
		b, err := os.ReadFile(f)
		if err != nil || !strings.Contains(string(b), cmd) {
			t.Errorf("%s does not name %s (%v)", f, cmd, err)
		}
	}
	b, _ := os.ReadFile("../../skills/cerne-authoring/SKILL.md")
	_, after, _ := strings.Cut(string(b), "never pull ideas in unasked.")
	if !strings.Contains(after[:min(len(after), 300)], "spec check") {
		t.Errorf("the ideas exception does not name spec check: %.300q", after)
	}
}
