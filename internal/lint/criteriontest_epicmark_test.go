package lint

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// emSpec: criterion 1 cites no child, 2 cites F-9102 (B), 3 cites F-9101 (A).
const emSpec = ctHead + "1. QUANDO a O SISTEMA DEVE b.\n2. QUANDO c O SISTEMA DEVE d, provado por [[F-9102]].\n3. QUANDO e O SISTEMA DEVE f, provado por [[F-9101]].\n"

// emRun runs the rule over an epic E-9100 with children F-9101 (A) and F-9102 (B).
func emRun(t *testing.T, marks ...TestMark) (all []store.Feature, repo string, ev []domain.Event, idx TestIndex) {
	t.Helper()
	repo = ctEpicRepo(t, map[string]string{"E-9100": emSpec, "F-9101": ctChildSpec, "F-9102": ctChildSpec})
	epic := ctFeat("E-9100", domain.StateInDevelopment)
	a, b := ctFeat("F-9101", domain.StateDone), ctFeat("F-9102", domain.StateDone)
	a.Parent, b.Parent = "E-9100", "E-9100"
	return []store.Feature{epic, a, b}, repo, []domain.Event{ctStarted("E-9100", ctAfter)}, ctIdx(marks...)
}

func emFindings(t *testing.T, marks ...TestMark) []Finding {
	all, repo, ev, idx := emRun(t, marks...)
	var out []Finding
	for _, f := range CriterionTestFindings(repo, all, ev, idx) {
		if f.Rule == RuleEpicMarkOtherChild {
			out = append(out, f)
		}
	}
	return out
}

func emLine(file string, line int, id string, n int) TestMark {
	return TestMark{ID: id, Nums: []int{n}, File: file, Line: line}
}

// F-0597 crit. 1
func TestEpicMarkOtherChild_MarkOnAnotherChildsLine(t *testing.T) {
	var marks []TestMark
	for i := 1; i <= 3; i++ {
		marks = append(marks, emLine("a_test.go", i, "F-9101", i), emLine("a_test.go", i, "E-9100", 2))
	}
	got := emFindings(t, marks...)
	if len(got) != 3 {
		t.Fatalf("findings = %d, want 3: %v", len(got), got)
	}
	for _, f := range got {
		if f.File != "a_test.go" || f.Line == 0 || f.Entity != "E-9100" {
			t.Errorf("finding without file/line/entity: %+v", f)
		}
		if !strings.HasPrefix(f.Detail, `marks "E-9100 crit. 2", but `) {
			t.Errorf("detail repeats the location or drifts: %s", f.Detail)
		}
		if !strings.Contains(f.Detail, " 3 cites F-9101") || !strings.Contains(f.Detail, "F-9102") {
			t.Errorf("detail does not point to criterion 3: %s", f.Detail)
		}
	}
	// the same lines marking the criterion that cites the child: silent
	marks = nil
	for i := 1; i <= 3; i++ {
		marks = append(marks, emLine("a_test.go", i, "F-9101", i), emLine("a_test.go", i, "E-9100", 3))
	}
	if got := emFindings(t, marks...); len(got) != 0 {
		t.Errorf("right criterion flagged: %v", got)
	}
}

// F-0597 crit. 1
func TestEpicMarkOtherChild_ChildNoCriterionCites(t *testing.T) {
	repo := ctEpicRepo(t, map[string]string{"E-9100": emSpec, "F-9101": ctChildSpec, "F-9102": ctChildSpec, "F-9103": ctChildSpec})
	epic := ctFeat("E-9100", domain.StateInDevelopment)
	kids := []store.Feature{ctFeat("F-9101", domain.StateDone), ctFeat("F-9102", domain.StateDone), ctFeat("F-9103", domain.StateDone)}
	for i := range kids {
		kids[i].Parent = "E-9100"
	}
	idx := ctIdx(emLine("a_test.go", 1, "F-9103", 1), emLine("a_test.go", 1, "E-9100", 2))
	var got []Finding
	for _, f := range CriterionTestFindings(repo, append([]store.Feature{epic}, kids...), []domain.Event{ctStarted("E-9100", ctAfter)}, idx) {
		if f.Rule == RuleEpicMarkOtherChild {
			got = append(got, f)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0].Detail, " of E-9100 cites F-9103") {
		t.Errorf("findings = %v", got)
	}
}

// F-0597 crit. 2
func TestEpicMarkOtherChild_FileFallback(t *testing.T) {
	got := emFindings(t, emLine("a_test.go", 1, "F-9101", 1), emLine("a_test.go", 9, "E-9100", 2))
	if len(got) != 1 || got[0].Line != 9 {
		t.Errorf("findings = %v, want one at line 9", got)
	}
}

// F-0597 crit. 3
func TestEpicMarkOtherChild_TwoChildrenOnTheLine(t *testing.T) {
	got := emFindings(t, emLine("a_test.go", 1, "F-9101", 1), emLine("a_test.go", 1, "F-9102", 2), emLine("a_test.go", 1, "E-9100", 2))
	if len(got) != 0 {
		t.Errorf("two-child test flagged: %v", got)
	}
}

// F-0597 crit. 4
func TestEpicMarkOtherChild_JourneyMarkIsQuiet(t *testing.T) {
	if got := emFindings(t, emLine("a_test.go", 1, "F-9101", 1), emLine("a_test.go", 1, "E-9100", 1)); len(got) != 0 {
		t.Errorf("criterion with no child flagged: %v", got)
	}
	if got := emFindings(t, emLine("j_test.go", 1, "E-9100", 2)); len(got) != 0 {
		t.Errorf("file with no child flagged: %v", got)
	}
}

// F-0597 crit. 5
func TestEpicMarkOtherChild_AdvisoryAndStillCovers(t *testing.T) {
	marks := []TestMark{emLine("a_test.go", 1, "F-9101", 1), emLine("a_test.go", 1, "E-9100", 2)}
	all, repo, ev, idx := emRun(t, marks...)
	got := emFindings(t, marks...)
	if len(got) != 1 || Blocking(got[0]) {
		t.Fatalf("want one advisory finding, got %v", got)
	}
	epic := all[0]
	for _, f := range CheckCriterionTests(repo, epic, all, ev, idx) {
		if f.Rule == RuleEpicMarkOtherChild {
			t.Errorf("complete gate carries the advisory: %v", f)
		}
		if f.Rule == RuleCriterionWithoutTest && strings.Contains(f.Detail, "criterion 2 of") {
			t.Errorf("wrong mark stopped covering criterion 2: %s", f.Detail)
		}
	}
}

// F-0597 crit. 1
func TestEpicMarkIssues_Structured(t *testing.T) {
	all, repo, _, idx := emRun(t, emLine("a_test.go", 1, "F-9101", 1), emLine("a_test.go", 1, "E-9100", 2))
	got := EpicMarkIssues(repo, "E-9100", all, idx)
	if len(got) != 1 {
		t.Fatalf("issues = %v", got)
	}
	i := got[0]
	if i.Epic != "E-9100" || i.Criterion != 2 || i.Mark.Line != 1 || len(i.Marked) != 1 || i.Marked[0] != "F-9101" || len(i.Cited) != 1 || i.Cited[0] != "F-9102" || len(i.CitedBy["F-9101"]) != 1 || i.CitedBy["F-9101"][0] != 3 {
		t.Errorf("issue = %+v", i)
	}
}
