package lint

import "testing"

// F-0534 crit. 3
func TestEpicCriteriaWithoutChild_OnlyFeatureTaskBugIdsCount(t *testing.T) {
	spec := []byte(ctHead + "1. QUANDO a O SISTEMA DEVE b, vide [[N-0001]].\n2. QUANDO c O SISTEMA DEVE d, vide [[E-0002]].\n3. QUANDO e O SISTEMA DEVE f, provado por [[T-0003]].\n4. QUANDO g O SISTEMA DEVE h, provado por [[B-0004]] e [[N-0001]].\n")
	got := EpicCriteriaWithoutChild(spec)
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("criteria warned = %v, want [1 2]", got)
	}
}

// B-0112: a child cited on a line under the numbered item counts, as one
// cited on its first line; a citation in the next criterion does not.
func TestEpicCriteriaWithoutChild_ChildCitedBelowTheFirstLine(t *testing.T) {
	spec := []byte(ctHead + "1. O fluxo inteiro:\n   - [[F-0001]] entrega a entrada.\n2. QUANDO c O SISTEMA DEVE d:\n   - detalhe.\n3. QUANDO e O SISTEMA DEVE f.\n\n   Provado por [[B-0004]].\n")
	if got := EpicCriteriaWithoutChild(spec); len(got) != 1 || got[0] != 2 {
		t.Errorf("criteria warned = %v, want [2]", got)
	}
}
