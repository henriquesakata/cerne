package lint

import "testing"

// F-0693 crit. 2
func TestCriterionTests_ManualMarkWithReasonDispenses(t *testing.T) {
	cases := []struct {
		name, spec, result string
		want               int // criteria still charged
	}{
		{"spec pt", ctPlainSpec + "4. QUANDO g O SISTEMA DEVE h (verificação manual: cada filho prova o seu campo).\n", "", 3},
		{"spec en", ctPlainSpec + "4. WHEN g THE SYSTEM SHALL h (manual verification: the child proves it).\n", "", 3},
		{"result pt", ctPlainSpec, "## Aceitação\n\n- critério 3 → filhos (verificação manual: provado nos filhos)\n", 2},
		{"result en", ctPlainSpec, "## Acceptance\n\n- criterion 3 → children (manual verification: proven there)\n", 2},
		{"look-alike does not dispense", ctPlainSpec + "4. QUANDO g O SISTEMA DEVE h (verificação manualmente feita).\n", "", 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ctUncovered(ctWithResult(t, c.spec, c.result)); len(got) != c.want {
				t.Errorf("findings = %d, want %d: %v", len(got), c.want, got)
			}
		})
	}
}
