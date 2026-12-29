package lint

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

// The record the lint teaches says a critic-only card owes none of it.
// F-0772 crit. 2
func TestGauntletFormNamesCriticOnly(t *testing.T) {
	for l, want := range map[doclang.Lang]string{doclang.PT: `"Barra: só o crítico (<reason>)"`, doclang.EN: `"Bar: critic only (<reason>)"`} {
		if got := gauntletForm(l); !strings.Contains(got, want) || !strings.Contains(got, "cerne gauntlet critic") {
			t.Errorf("form of %v: %s", l, got)
		}
	}
}
