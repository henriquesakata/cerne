package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0580 crit. 3: the interview request names the guide topic, so an agent
// without the skill installed finds the protocol.
func TestInterviewAskNamesTheGuideTopic(t *testing.T) {
	if !strings.Contains(guide.InterviewAsk, `cerne guide "interview"`) {
		t.Fatalf("InterviewAsk lacks the guide topic: %q", guide.InterviewAsk)
	}
}

// F-0580 crit. 6: asking the guide about the interview lands on the skill's
// Initial interview section.
func TestGuideAnswersTheInterview(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"interview", "how do I interview the human about this project"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		if !strings.Contains(got[0].Title, "Initial interview") {
			t.Fatalf("%q: first result is %q (%s)", q, got[0].Title, got[0].Source)
		}
	}
}

// F-0581 crit. 1: the interview request asks the agent to show what it will
// record and wait for the human's yes, no longer to record each answer, and
// still names the guide topic.
func TestInterviewAskWaitsForTheYes(t *testing.T) {
	for _, want := range []string{"show me what you will record", "wait for my yes before writing", `cerne guide "interview"`} {
		if !strings.Contains(guide.InterviewAsk, want) {
			t.Errorf("InterviewAsk lacks %q: %q", want, guide.InterviewAsk)
		}
	}
	if strings.Contains(guide.InterviewAsk, "record each answer") {
		t.Errorf("InterviewAsk still asks to record each answer: %q", guide.InterviewAsk)
	}
}

// F-0581 crit. 5: the first-week guide quotes the interview request as it is,
// in the init closing and in the cerne next block.
func TestFirstWeekShowsTheInterviewAsk(t *testing.T) {
	raw, err := os.ReadFile("../../docs/first-week.md")
	if err != nil {
		t.Fatal(err)
	}
	// Every quote of the interview request is the current one, and both
	// blocks carry it.
	n := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, "Use cerne to interview me") {
			continue
		}
		n++
		if !strings.Contains(line, `"`+guide.InterviewAsk+`"`) {
			t.Errorf("docs/first-week.md quotes a stale interview request: %q", line)
		}
	}
	if n < 2 {
		t.Errorf("docs/first-week.md quotes InterviewAsk %d times, want the init and cerne next blocks", n)
	}
}

// F-0581 crit. 2: the guide returns the whole Initial interview section, with
// the table rule, not cut short by the guide's text limit.
func TestGuideReturnsTheWholeInterview(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "interview", 1)
	if len(got) == 0 || !strings.Contains(got[0].Title, "Initial interview") {
		t.Fatalf("no Initial interview section: %+v", got)
	}
	if strings.HasSuffix(got[0].Text, "…") {
		t.Errorf("the guide cuts the section:\n%s", got[0].Text)
	}
	for _, want := range []string{"Never write before the human's yes", "the human did not say", "stop when the human says"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("guide answer lacks %q:\n%s", want, got[0].Text)
		}
	}
}
