package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// A card that asks for the critic only, and a task that inherits from one,
// never hold the Gauntlet condition, a won round in the result included.
// F-0772 crit. 9
func TestRiskHoldsACriticOnlyCard(t *testing.T) {
	const reason = "the bar asks for the critic only: no blind comparison"
	const criticSpec = "# Doc\n\n## Objetivo e critérios de aceitação\n\n1. Um.\n2. Dois.\n\n## Verificação\n\n" + criticOnlyBar
	for name, f := range map[string]store.Feature{
		"the card":            {ID: "F-0001", Facets: []string{"code"}},
		"the inheriting task": {ID: "T-0002", Parent: "F-0001", Facets: []string{"code"}},
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir := t.TempDir(), t.TempDir()
			calibrating(t, projDir, 0)
			riskRepo(t, projDir, nil, cleanChange())
			for rel, body := range map[string]string{
				"F-0001/spec.md":   criticSpec,
				"F-0001/result.md": riskResult("vitória"),
				"T-0002/spec.md":   "# Doc\n\n## Verificação\n\nBarra: herdada de F-0001\n",
			} {
				riskWrite(t, repoDir, filepath.Join("content", "features", rel), body)
			}
			ra := assessRisk(repoDir, projDir, f)
			if ra.Gauntlet.Holds || ra.Gauntlet.Found != reason || ra.Low() {
				t.Fatalf("gauntlet = %+v, low %v; want held with %q", ra.Gauntlet, ra.Low(), reason)
			}
			if !slices.ContainsFunc(ra.Held(), func(l string) bool { return strings.Contains(l, reason) }) {
				t.Errorf("Held() = %q, want the reason", ra.Held())
			}
		})
	}
}
