package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0718 crit. 6: the question about an idea that did not work ranks first the
// entry that records it as a research, keeps or drops the idea, and reads the
// earlier research before testing again.
func TestIdeaTestedQuestionRanksFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "I tested an idea and it did not work, where do I record what I learned?", 1)
	if len(got) != 1 {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"--informs I-NNNN", "condition to take it up again", "cerne idea drop I-NNNN --reason", "see Q-NNNN", "Before testing an idea again"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("rank 1 lacks %q:\n%s", want, got[0].Text)
		}
	}
}
