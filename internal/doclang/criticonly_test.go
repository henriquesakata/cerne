package doclang

import (
	"strings"
	"testing"
)

// The draft prompts name the critic-only form and when it suits.
// F-0772 crit. 1
func TestDirectiveNamesCriticOnly(t *testing.T) {
	for l, want := range map[Lang]string{PT: `"Barra: só o crítico (<reason>)"`, EN: `"Bar: critic only (<reason>)"`} {
		if got := Directive(l); !strings.Contains(got, want) || !strings.Contains(got, "nothing of the same class to compare side by side") {
			t.Errorf("directive of %v:\n%s", l, got)
		}
	}
}
