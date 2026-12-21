package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersExperiences (F-0697 crit. 7): asked how to find what happened
// in old deliveries about a subject, the guide answers with the experiences
// entry first.
func TestGuideAnswersExperiences(t *testing.T) {
	// F-0697 crit. 7
	for _, q := range []string{
		"how do I find what happened in past deliveries about a subject?",
		"como acho o que aconteceu em entregas antigas sobre um assunto?",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "How do I find what happened in past deliveries") {
			t.Fatalf("%q: rank 1 is not the experiences entry: %+v", q, got)
		}
		for _, want := range []string{"cerne search", "F-NNNN/experience", "Experiences", "no transcript"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}
