package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// F-0785 crit. 10: "spec review" answers with the critic's text first.
func TestGuideExplainsTheSpecReview(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "spec review", 1)
	if len(got) == 0 || got[0].Title != "Spec review" {
		t.Fatalf("rank 1 is not the entry: %+v", got)
	}
	if strings.HasSuffix(got[0].Text, "…") {
		t.Errorf("the guide cuts the section at %d characters", maxText)
	}
	for _, want := range []string{
		"fresh context", "did not write the spec", "can read the code",
		"file:line", "run it and compare", "throwaway", // 1
		"measure it and report the number",                      // 2
		"testable as written", "contradict", "would still fail", // 3
		"force a design decision",                                         // 4
		"Where else this shows up", "Onde mais aparece", "tests that pin", // 5
		"first line", "one finding per line", "could not check",
		"standard or advanced", "before asking for the approval", "once",
		"cerne spec review <id> --verdict", "--spec-changed",
		"what the person asked", "nothing missing or added", // F-0810 crit. 13
		"gets the earlier findings", "Never ask another critic about the same text", "nothing needs changing", "smaller finding",
	} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
