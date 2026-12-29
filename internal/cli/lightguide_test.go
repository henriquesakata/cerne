package cli

import (
	"strings"
	"testing"
)

// F-0779 crit. 11
func TestGuideAnswersWhatChangesForALightCard(t *testing.T) {
	out, err := execCerne(t, "guide", "what changes for a light card")
	if err != nil {
		t.Fatalf("guide: %v\n%s", err, out)
	}
	first := out
	if parts := strings.SplitN(out, "\n## ", 3); len(parts) == 3 {
		first = parts[0] + parts[1]
	}
	for _, want := range []string{"needs no plan", "Result and Acceptance"} {
		if !strings.Contains(first, want) {
			t.Errorf("first section lacks %q:\n%s", want, out)
		}
	}
}
