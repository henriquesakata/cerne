package hooks

import "testing"

// F-0699 crit. 12: the parity table has the "Caveats (CV-)" row, with a value
// for every provider (the golden of docs/provider-parity.md pins the text).
func TestParityHasCaveatsRow(t *testing.T) {
	for _, r := range ParityRows() {
		if r.Capability != "Caveats (CV-)" {
			continue
		}
		for _, p := range []Provider{ProviderClaude, ProviderCursor, ProviderCodex, ProviderGemini, ProviderCopilot, ProviderDroid} {
			if r.For(p) == "" {
				t.Errorf("Caveats (CV-) has no value for %s", p)
			}
		}
		return
	}
	t.Fatal("no Caveats (CV-) row in the parity table")
}
