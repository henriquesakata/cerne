package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0580 crit. 3: the interview request names the guide topic, so an agent
// without the skill installed finds the protocol.
func TestInterviewAskNamesTheGuideTopic(t *testing.T) {
	if !strings.Contains(guide.InterviewAsk, `cerne guide "interview"`) {
		t.Fatalf("InterviewAsk lacks the guide topic: %q", guide.InterviewAsk)
	}
}
