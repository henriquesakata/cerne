package spectmpl

import (
	"strings"
	"testing"
)

// The spec guide teaches the critic-only form in both languages, and a light
// project's scaffold drops it with the rest of the Gauntlet sentence.
// F-0772 crit. 1
func TestGuideTeachesCriticOnly(t *testing.T) {
	for guide, want := range map[string]string{
		gauntletGuidePT: `"Barra: só o crítico (<motivo>)"`,
		gauntletGuideEN: `"Bar: critic only (<reason>)"`,
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("guide lacks %s", want)
		}
		if WithoutGauntlet("x"+guide) != "x" {
			t.Error("the light scaffold keeps the Gauntlet sentence")
		}
	}
}
