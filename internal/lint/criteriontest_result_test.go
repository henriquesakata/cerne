package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const ctPlainSpec = "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b.\n2. QUANDO c O SISTEMA DEVE d.\n3. QUANDO e O SISTEMA DEVE f.\n"

func ctWithResult(t *testing.T, spec, result string) string {
	t.Helper()
	repo := ctRepo(t, "F-9001", spec)
	p := filepath.Join(repo, "content", "features", "F-9001", "result.md")
	if err := os.WriteFile(p, []byte(result), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func ctUncovered(repo string) []Finding {
	return CriterionTestFindings(repo, []store.Feature{ctFeat("F-9001", domain.StateInDevelopment)},
		[]domain.Event{ctStarted("F-9001", ctAfter)}, ctIdx())
}

// F-0553 crit. 1, 2
func TestCriterionTests_ResultMark(t *testing.T) {
	cases := []struct {
		name, result string
		want         int // criteria still charged
	}{
		{"pt single", "## Aceitação\n\n- critério 3 → decisão (verificação manual): ok\n", 2},
		{"en single", "## Acceptance\n\n- criterion 3 → decision (manual verification)\n", 2},
		{"two cited by plural", "## Aceitação\n\n- critérios 2 e 3 (verificação manual)\n", 3},
		{"two cited by singular", "## Aceitação\n\n- critério 2 e critério 3 (verificação manual)\n", 3},
		{"outside acceptance", "## Resultado\n\n- critério 3 (verificação manual)\n", 3},
		{"under subheading", "## Aceitação\n\n### Detalhe\n\n- critério 3 (verificação manual)\n", 2},
		{"fenced comment before mark", "## Aceitação\n\n```sh\n# comment\n```\n\n- critério 3 (verificação manual)\n", 2},
		{"no mark","## Aceitação\n\n- critério 3 → teste\n", 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ctUncovered(ctWithResult(t, ctPlainSpec, c.result))
			if len(got) != c.want {
				t.Errorf("findings = %v, want %d", got, c.want)
			}
		})
	}
}

// F-0553 crit. 1
func TestCriterionCoverage_ResultMarkIsManual(t *testing.T) {
	repo := ctWithResult(t, ctPlainSpec, "## Aceitação\n\n- critério 3 (verificação manual)\n")
	_, _, manual := CriterionCoverage(repo, "F-9001", ctIdx())
	if len(manual) != 1 || manual[0] != 3 {
		t.Errorf("manual = %v, want [3]", manual)
	}
}

// F-0553 crit. 4
func TestCriterionTests_MessageNamesBothPlaces(t *testing.T) {
	got := ctUncovered(ctRepo(t, "F-9001", ctPlainSpec))
	if len(got) == 0 || !strings.Contains(got[0].Detail, "Acceptance line that cites only that criterion") {
		t.Errorf("detail = %v", got)
	}
}

// F-0553 crit. 5
func TestCriterionTests_SpecMarkStillExempts(t *testing.T) {
	spec := ctPlainSpec + "4. QUANDO g O SISTEMA DEVE h (verificação manual).\n"
	if got := ctUncovered(ctRepo(t, "F-9001", spec)); len(got) != 3 {
		t.Errorf("findings = %v, want 3", got)
	}
}
