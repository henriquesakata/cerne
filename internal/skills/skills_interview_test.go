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
	doc := readFile(t, "cerne-authoring/reference/notes-and-knowledge.md")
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
	if m := ptNoise.FindString(sec); m != "" {
		t.Errorf("section has Portuguese %q", m)
	}
}
