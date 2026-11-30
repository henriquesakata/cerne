package lint

import (
	"os"
	"path/filepath"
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
