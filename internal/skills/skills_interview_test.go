package skills

import (
	"strings"
	"testing"
)

// F-0580 crit. 5: the skill's knowledge reference teaches the initial
// interview: the base questions, rounds of at most three, search before
// recording, the route of each answer, the table shown before writing and
// when to stop. English only; SKILL.md itself does not change.
func TestSkillTeachesTheInitialInterview(t *testing.T) {
	doc := readFile(t, "../../skills/cerne-authoring/reference/notes-and-knowledge.md")
	i := strings.Index(doc, "### Initial interview")
	if i < 0 {
		t.Fatal("no Initial interview section")
	}
	sec := doc[i:]
	if j := strings.Index(sec[4:], "\n#"); j >= 0 {
		sec = sec[:j+4]
	}
	for _, want := range []string{
		"what the project is", "decisions in force", "traps", "external sources", "conventions",
		"at most three questions per round",
		"`cerne search`", "`cerne note list`",
		"`cerne note new`", "`cerne decision new`", "`cerne reference new`",
		"table", "wait for the human's yes",
		"stop when the human says",
	} {
		if !strings.Contains(sec, want) {
			t.Errorf("Initial interview section lacks %q:\n%s", want, sec)
		}
	}
	// F-0581 crit. 3: the table rule comes first, before the questions, and
	// marks every line the human did not say.
	rule, questions := strings.Index(sec, "Never write before the human's yes"), strings.Index(sec, "at most three questions per round")
	if rule < 0 || rule > questions {
		t.Errorf("the table rule (at %d) does not come before the questions (at %d):\n%s", rule, questions, sec)
	}
	for _, want := range []string{"kind, title, one line of content", "mark every line the human did not say", "after a fix, show the fixed rows again", "Search before the table"} {
		if !strings.Contains(sec, want) {
			t.Errorf("Initial interview section lacks %q:\n%s", want, sec)
		}
	}
	if m := ptNoise.FindString(sec); m != "" {
		t.Errorf("section has Portuguese %q", m)
	}
}
