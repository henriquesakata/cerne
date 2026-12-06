package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// ctEpicRepo writes the specs of an epic and its children into one backend.
func ctEpicRepo(t *testing.T, specs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for id, spec := range specs {
		p := filepath.Join(dir, "content", "features", id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "spec.md"), []byte(spec), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const ctHead = "## Objetivo e critérios de aceitação\n\n"

const ctChildSpec = ctHead + "1. QUANDO a O SISTEMA DEVE b.\n2. QUANDO c O SISTEMA DEVE d (verificação manual).\n"

// F-0534 crit. 1, 2
func TestCriterionTests_EpicCriterionProvenByChildren(t *testing.T) {
	marked := TestMark{ID: "F-9101", Nums: []int{1}, File: "a", Line: 1}
	cite := ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9101]].\n"
	cases := []struct {
		name     string
		epicSpec string
		childSt  domain.FeatureState
		marks    []TestMark
		extra    []store.Feature
		want     int // findings on the epic
	}{
		{"cites a proven child", cite, domain.StateImplemented, []TestMark{marked}, nil, 0},
		{"child still in development", cite, domain.StateInDevelopment, []TestMark{marked}, nil, 1},
		{"child has a criterion without mark", cite, domain.StateDone, nil, nil, 1},
		{"cites no child", ctHead + "1. QUANDO a O SISTEMA DEVE b.\n", domain.StateDone, []TestMark{marked}, nil, 1},
		{"cites a feature that is no child", ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9102]].\n", domain.StateDone, []TestMark{marked},
			[]store.Feature{{ID: "F-9102", State: domain.StateDone}}, 1},
		{"cites a child and a stranger", ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9101]] e [[F-9102]].\n", domain.StateDone, []TestMark{marked},
			[]store.Feature{{ID: "F-9102", State: domain.StateDone}}, 1},
		{"rejected child", cite, domain.StateRejected, []TestMark{marked}, nil, 1},
		{"superseded child", cite, domain.StateSuperseded, []TestMark{marked}, nil, 1},
		{"criterion cites the epic itself", ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[E-9100]].\n", domain.StateDone, []TestMark{marked}, nil, 1},
		{"citation inside a code span", ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por `[[F-9101]]`.\n", domain.StateDone, []TestMark{marked}, nil, 1},
		{"own mark still counts", ctHead + "1. QUANDO a O SISTEMA DEVE b.\n", domain.StateInDevelopment, []TestMark{{ID: "E-9100", Nums: []int{1}, File: "a", Line: 2}}, nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := ctEpicRepo(t, map[string]string{"E-9100": c.epicSpec, "F-9101": ctChildSpec, "F-9102": ctChildSpec})
			epic := ctFeat("E-9100", domain.StateInDevelopment)
			child := ctFeat("F-9101", c.childSt)
			child.Parent = "E-9100"
			all := append([]store.Feature{epic, child}, c.extra...)
			ev := []domain.Event{ctStarted("E-9100", ctAfter)}
			n := 0
			for _, fi := range CriterionTestFindings(repo, all, ev, ctIdx(c.marks...)) {
				if fi.Entity == "E-9100" {
					n++
				}
			}
			if n != c.want {
				t.Errorf("findings on the epic = %d, want %d", n, c.want)
			}
		})
	}
}

// F-0534 crit. 4
func TestCriterionTests_PlainFeatureCitingAnotherIsStillCharged(t *testing.T) {
	repo := ctEpicRepo(t, map[string]string{"F-9200": ctHead + "1. QUANDO a O SISTEMA DEVE b, vide [[F-9201]].\n", "F-9201": ctHead + "1. QUANDO a O SISTEMA DEVE b.\n"})
	f := ctFeat("F-9200", domain.StateInDevelopment)
	other := ctFeat("F-9201", domain.StateDone)
	ev := []domain.Event{ctStarted("F-9200", ctAfter)}
	idx := ctIdx(TestMark{ID: "F-9201", Nums: []int{1}, File: "a", Line: 1})
	if got := CriterionTestFindings(repo, []store.Feature{f, other}, ev, idx); len(got) != 1 {
		t.Errorf("plain feature findings = %v, want 1", ctRules(got))
	}
}

// F-0534 crit. 1
func TestCheckCriterionTestsWith_EpicSeesItsChildren(t *testing.T) {
	repo := ctEpicRepo(t, map[string]string{"E-9100": ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9101]].\n", "F-9101": ctHead + "1. QUANDO a O SISTEMA DEVE b.\n"})
	epic := ctFeat("E-9100", domain.StateInDevelopment)
	child := ctFeat("F-9101", domain.StateImplemented)
	child.Parent = "E-9100"
	ev := []domain.Event{ctStarted("E-9100", ctAfter)}
	idx := ctIdx(TestMark{ID: "F-9101", Nums: []int{1}, File: "a", Line: 1})
	if got := CheckCriterionTests(repo, epic, []store.Feature{epic, child}, ev, idx); len(got) != 0 {
		t.Errorf("proven epic refused: %v", got)
	}
	if got := CheckCriterionTests(repo, epic, []store.Feature{epic}, ev, idx); len(got) != 1 {
		t.Errorf("epic with no child loaded: findings = %v, want 1", ctRules(got))
	}
}

// B-0112: an epic criterion that lists its children on the lines under the
// numbered item (sub-bullets, a closing paragraph) is proven by them, as one
// that cites them on its first line; every id its whole body cites must still
// be a proven child, and the body stops at the next numbered item.
func TestCriterionTests_EpicChildrenCitedBelowTheFirstLine(t *testing.T) {
	marked := []TestMark{{ID: "F-9101", Nums: []int{1}, File: "a", Line: 1}, {ID: "F-9103", Nums: []int{1}, File: "a", Line: 2}}
	cases := []struct {
		name     string
		epicSpec string
		want     []string // detail fragments of the findings on the epic, in order
	}{
		{"children in sub-bullets", ctHead + "1. O fluxo inteiro funciona:\n   - [[F-9101]] entrega a entrada;\n   - [[F-9103]] entrega a saída.\n", nil},
		{"child in the closing paragraph", ctHead + "1. Uma lista:\n   - a;\n   - b.\n\n   Provado por [[F-9101]].\n", nil},
		{"a stranger in a sub-bullet", ctHead + "1. O fluxo inteiro funciona:\n   - [[F-9101]] entrega a entrada;\n   - [[F-9102]] entrega a saída.\n", []string{"cites F-9102, which is not a child"}},
		{"a later criterion's child is not lent back", ctHead + "1. QUANDO a O SISTEMA DEVE b:\n   - detalhe.\n2. QUANDO c O SISTEMA DEVE d, provado por [[F-9101]].\n", []string{"critério 1 "}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := ctEpicRepo(t, map[string]string{"E-9100": c.epicSpec, "F-9101": ctChildSpec, "F-9102": ctChildSpec, "F-9103": ctChildSpec})
			epic := ctFeat("E-9100", domain.StateInDevelopment)
			all := []store.Feature{epic, {ID: "F-9102", State: domain.StateDone}}
			for _, id := range []string{"F-9101", "F-9103"} {
				k := ctFeat(id, domain.StateImplemented)
				k.Parent = "E-9100"
				all = append(all, k)
			}
			var got []Finding
			for _, fi := range CriterionTestFindings(repo, all, []domain.Event{ctStarted("E-9100", ctAfter)}, ctIdx(marked...)) {
				if fi.Entity == "E-9100" {
					got = append(got, fi)
				}
			}
			if len(got) != len(c.want) {
				t.Fatalf("findings on the epic = %+v, want %d", got, len(c.want))
			}
			for i, w := range c.want {
				if !strings.Contains(got[i].Detail, w) {
					t.Errorf("finding %d = %q, want it to contain %q", i, got[i].Detail, w)
				}
			}
		})
	}
}
