package skills

import (
	"strings"
	"testing"
)

// F-0779 crit. 11
func TestCerneAuthoringSaysWhatTheLightLevelChanges(t *testing.T) {
	c := fullAuthoring(t)
	for _, want := range []string{"A light feature needs no plan", "a light card's result is born with Result and Acceptance only"} {
		if !strings.Contains(c, want) {
			t.Errorf("skill missing %q", want)
		}
	}
}
