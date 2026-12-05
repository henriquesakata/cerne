package guide_test

import (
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
