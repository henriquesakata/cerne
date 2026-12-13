package lint

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestEpicCoverage reads one row per criterion of an epic and checks each
// verdict and reason against the criterion-without-test finding of the same
// fixture: the coverage, the lint and the complete never disagree.
// F-0598 crit. 2, 3
func TestEpicCoverage(t *testing.T) {
	epicSpec := ctHead +
		"1. QUANDO a O SISTEMA DEVE b, provado por [[F-9101]].\n" +
		"2. QUANDO c O SISTEMA DEVE d, provado por [[F-9102]].\n" +
		"3. QUANDO e O SISTEMA DEVE f, provado por [[F-9103]].\n" +
		"4. QUANDO g O SISTEMA DEVE h, provado por [[F-9104]].\n" +
		"5. QUANDO i O SISTEMA DEVE j.\n" +
		"6. QUANDO k O SISTEMA DEVE l (verificação manual).\n" +
		"7. QUANDO m O SISTEMA DEVE n.\n"
	repo := ctEpicRepo(t, map[string]string{"E-9100": epicSpec, "F-9101": ctChildSpec, "F-9102": ctChildSpec, "F-9103": ctChildSpec, "F-9104": ctChildSpec})
	epic := ctFeat("E-9100", domain.StateInDevelopment)
	all := []store.Feature{epic, ctFeat("F-9104", domain.StateDone)}
	for id, st := range map[string]domain.FeatureState{"F-9101": domain.StateImplemented, "F-9102": domain.StateInDevelopment, "F-9103": domain.StateDone} {
		k := ctFeat(id, st)
		k.Parent = "E-9100"
		all = append(all, k)
	}
	own := TestMark{ID: "E-9100", Nums: []int{5}, File: "x_test.go", Line: 7}
	idx := ctIdx(TestMark{ID: "F-9101", Nums: []int{1}, File: "a", Line: 1}, TestMark{ID: "F-9102", Nums: []int{1}, File: "a", Line: 2}, own)

	type row struct {
		cited   []string
		covered bool
		manual  bool
		marks   int
		why     string
	}
	want := map[int]row{
		1: {cited: []string{"F-9101"}, covered: true},
		2: {cited: []string{"F-9102"}, why: "the child F-9102 it cites is in_development, not implemented yet"},
		3: {cited: []string{"F-9103"}, why: "the child F-9103 it cites still has a criterion with no test mark"},
		4: {cited: []string{"F-9104"}, why: "it cites F-9104, which is not a child of E-9100"},
		5: {covered: true, marks: 1},
		6: {covered: true, manual: true},
		7: {why: `no test marked "E-9100 crit. 7" and no child cited`},
	}
	got := EpicCoverage(repo, epic, all, idx)
	if len(got) != len(want) {
		t.Fatalf("rows = %d, want %d: %+v", len(got), len(want), got)
	}
	findings := CriterionTestFindings(repo, all, []domain.Event{ctStarted("E-9100", ctAfter)}, idx)
	for i, c := range got {
		w := want[i+1]
		if c.N != i+1 || !slices.Equal(c.Cited, w.cited) || c.Covered != w.covered || c.Manual != w.manual || len(c.EpicMarks) != w.marks || c.Why != w.why {
			t.Errorf("criterion %d = %+v, want %+v", i+1, c, w)
		}
		if c.Text == "" {
			t.Errorf("criterion %d has no text", c.N)
		}
		var lintSays []string
		for _, f := range findings {
			if f.Entity == "E-9100" && f.Rule == RuleCriterionWithoutTest && strings.Contains(f.Detail, fmt.Sprintf(`"E-9100 crit. %d"`, c.N)) {
				lintSays = append(lintSays, f.Detail)
			}
		}
		switch {
		case c.Covered && len(lintSays) != 0:
			t.Errorf("criterion %d covered, but the lint charges it: %v", c.N, lintSays)
		case !c.Covered && len(lintSays) != 1:
			t.Errorf("criterion %d open, but the lint findings are %v", c.N, lintSays)
		case !c.Covered && len(c.Cited) > 0 && !strings.HasSuffix(lintSays[0], "; "+c.Why):
			t.Errorf("criterion %d: coverage says %q, the lint says %q", c.N, c.Why, lintSays[0])
		}
	}
	if m := got[4].EpicMarks; len(m) == 1 && (m[0].File != "x_test.go" || m[0].Line != 7) {
		t.Errorf("epic mark = %+v, want x_test.go:7", m[0])
	}
}
