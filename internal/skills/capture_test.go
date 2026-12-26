package skills

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

const captureHeading = "### Capture what you learned"

// maxSection is where `cerne guide` cuts a section.
const maxSection = 1200

// F-0758 crit. 2: agents rarely open reference/, so what decides whether to
// record lives in SKILL.md itself.
func TestAuthoringCarriesTheCaptureRule(t *testing.T) {
	c := All()[0].Content
	_, section, ok := strings.Cut(c, "\n"+captureHeading)
	if !ok {
		t.Fatalf("SKILL.md has no %q section", captureHeading)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, want := range []string{
		"several attempts", "a user correction", "project fact you did not know", "likely to recur",
		"\"remember this\"", "\"lembra disso\"",
		"without asking for permission", "report what you recorded and its id",
		"it was costly to learn, it applies again, and it is written nowhere else",
		"Look for an existing note first", "update it instead of creating a near-duplicate",
		"never a guess", "why it is true and what breaks if ignored", "a procedure missing any of those three",
		"`cerne runbook new", "`cerne note new", "local agent memory", "skip",
		"Never record secrets",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the capture rule in SKILL.md lacks %q", want)
		}
	}
}

// F-0758 crit. 2: the budget leaves slack under the 30,720 ceiling.
func TestAuthoringKeepsSlackUnderTheBudget(t *testing.T) {
	if n := len(All()[0].Content); n > 29700 {
		t.Errorf("SKILL.md is %d bytes, the F-0758 target is 29700", n)
	}
}

// F-0758 crit. 4
func TestAuthoringDescriptionTriggersCapture(t *testing.T) {
	_, desc, _ := frontmatter(t, All()[0].Content)
	for _, want := range []string{
		"remember this", "lembra disso", "without being asked",
		// all an agent reads when it records without opening the skill
		"why it is true and what breaks if it is ignored",
		// the triggers it already had
		"plan, finish, or manage a feature", "cerne next", "cerne guide", "cerne note new",
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("description lacks %q", want)
		}
	}
	if n := utf8.RuneCountInString(desc); n > 1024 {
		t.Errorf("description is %d characters, the cap is 1024", n)
	}
}

// F-0758 crit. 3: the guide cuts a section at 1,200 characters.
func TestCaptureSectionsFitTheGuide(t *testing.T) {
	_, section, ok := strings.Cut(All()[0].Content, "\n"+captureHeading)
	if !ok {
		t.Fatalf("SKILL.md has no %q section", captureHeading)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	sections := []string{captureHeading + section}
	ref, err := os.ReadFile(referenceDir + "/capturing-knowledge.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range strings.Split(string(ref), "\n## ") {
		sections = append(sections, strings.Split(s, "\n### ")...)
	}
	for _, s := range sections {
		if n := utf8.RuneCountInString(s); n > maxSection {
			t.Errorf("section of %d characters: %.60q", n, s)
		}
	}
}

// F-0758 crit. 3: every sentence of cerne-self-learning is whole in
// cerne-authoring, or named here as changed on purpose.
func TestNoSentenceOfSelfLearningIsLost(t *testing.T) {
	old, err := os.ReadFile("testdata/skill-before-f0758.md")
	if err != nil {
		t.Fatal(err)
	}
	assertNoSentenceLost(t, string(old), func(s string) bool {
		for _, r := range f0758Rewritten {
			if strings.HasPrefix(s, r) {
				return true
			}
		}
		return false
	}, "f0758Rewritten")
}
