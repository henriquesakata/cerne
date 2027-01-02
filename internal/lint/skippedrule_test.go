package lint

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var (
	skipNew = skippedTestSince.Add(24 * time.Hour)
	skipOld = skippedTestSince.Add(-24 * time.Hour)
)

const oneCriterion = "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b.\n"

func skippedMark(id string, line int, nums ...int) TestMark {
	return TestMark{ID: id, Nums: nums, File: "a_test.go", Line: line, Skipped: true}
}

// details is the details of the findings of f, one per line.
func skipDetails(fs []Finding) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Rule+": "+f.Detail)
	}
	return strings.Join(out, "\n")
}

// F-0833 crit. 1, 2
func TestSkippedRule_FeatureAndBug(t *testing.T) {
	repo := ctRepo(t, "F-9001", oneCriterion)
	for id, mark := range map[string]TestMark{"F-9001": skippedMark("F-9001", 7, 1), "B-9002": skippedMark("B-9002", 8)} {
		f := ctFeat(id, domain.StateInDevelopment)
		ev := []domain.Event{ctStarted(id, skipNew)}
		got := skipDetails(CriterionTestFindings(repo, []store.Feature{f}, ev, ctIdx(mark)))
		for _, want := range []string{RuleCriterionWithoutTest, "a_test.go:", "always skipped"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: finding %q lacks %q", id, got, want)
			}
		}
		if strings.Contains(got, "has no test marked") || strings.Contains(got, "has no regression test marked") {
			t.Errorf("%s: finding %q says there is no mark", id, got)
		}
		if n := MarkedCriteria(repo, f, nil, ev, ctIdx(mark)); len(n) != 0 {
			t.Errorf("%s: marked = %v, want none", id, n)
		}
	}
	ev := []domain.Event{ctStarted("F-9001", skipNew)}
	idx := ctIdx(skippedMark("F-9001", 7, 1)).ChargedTo("F-9001", ev)
	if _, tested, _ := CriterionCoverage(repo, "F-9001", idx); len(tested) != 0 {
		t.Errorf("tested = %v, want none", tested)
	}
	if note := SkippedMarkNote(idx, "F-9001", 1); !strings.Contains(note, "a_test.go:7") {
		t.Errorf("note = %q", note)
	}
}

// skipEpic is an epic with one criterion that cites its child F-9011 and one
// it marks itself.
func skipEpic(t *testing.T) (string, store.Feature, []store.Feature) {
	t.Helper()
	repo := ctEpicRepo(t, map[string]string{
		"F-9010": ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9011]].\n2. QUANDO c O SISTEMA DEVE d.\n",
		"F-9011": ctHead + "1. QUANDO a O SISTEMA DEVE b.\n",
	})
	epic := ctFeat("F-9010", domain.StateInDevelopment)
	kid := ctFeat("F-9011", domain.StateDone)
	kid.Parent = "F-9010"
	return repo, epic, []store.Feature{epic, kid}
}

// F-0833 crit. 1, 2, 7
func TestSkippedRule_EpicAndItsChild(t *testing.T) {
	repo, epic, all := skipEpic(t)
	idx := ctIdx(skippedMark("F-9011", 3, 1), skippedMark("F-9010", 9, 2))
	// the epic is the card charged: its date decides, not the child's
	ev := []domain.Event{ctStarted("F-9010", skipNew), ctStarted("F-9011", skipOld)}
	got := skipDetails(CheckCriterionTests(repo, epic, all, ev, idx))
	for _, want := range []string{"a_test.go:3", "a_test.go:9", "always skipped", "F-9011"} {
		if !strings.Contains(got, want) {
			t.Errorf("findings %q lack %q", got, want)
		}
	}
	cov := EpicCoverage(repo, epic, all, idx.ChargedTo("F-9010", ev))
	for i, want := range []string{"a_test.go:3", "a_test.go:9"} {
		if c := cov[i]; c.Covered || len(c.EpicMarks) != 0 || !strings.Contains(c.Why, want) || !strings.Contains(c.Why, "always skipped") {
			t.Errorf("criterion %d = %+v", c.N, c)
		}
	}
	old := []domain.Event{ctStarted("F-9010", skipOld), ctStarted("F-9011", skipNew)}
	if got := CheckCriterionTests(repo, epic, all, old, idx); len(got) != 0 {
		t.Errorf("old epic refused: %s", skipDetails(got))
	}
	if cov := EpicCoverage(repo, epic, all, idx.ChargedTo("F-9010", old)); !cov[0].Covered || !cov[1].Covered || len(cov[1].EpicMarks) != 1 {
		t.Errorf("old epic coverage = %+v", cov)
	}
}

// F-0833 crit. 6
func TestSkippedRule_OrphanStaysAndAnotherMarkProves(t *testing.T) {
	repo := ctRepo(t, "F-9001", oneCriterion)
	f := ctFeat("F-9001", domain.StateInDevelopment)
	ev := []domain.Event{ctStarted("F-9001", skipNew)}
	running := TestMark{ID: "F-9001", Nums: []int{1}, File: "b_test.go", Line: 2}
	got := CheckCriterionTests(repo, f, nil, ev, ctIdx(skippedMark("F-9001", 7, 1, 4), running))
	if rules := ctRules(got); !slices.Equal(rules, []string{RuleOrphanCriterionTest + ":F-9001"}) {
		t.Errorf("findings = %v", skipDetails(got))
	}
}

// F-0833 crit. 7
func TestSkippedRule_CutoffIsTheCardsLatestStart(t *testing.T) {
	repo := ctRepo(t, "F-9001", oneCriterion)
	f := ctFeat("F-9001", domain.StateDone)
	idx := ctIdx(skippedMark("F-9001", 7, 1))
	for name, c := range map[string]struct {
		starts []time.Time
		proves bool
	}{
		"before":        {[]time.Time{skipOld}, true},
		"on the cutoff": {[]time.Time{skippedTestSince}, true},
		"after":         {[]time.Time{skipNew}, false},
		"started again": {[]time.Time{skipOld, skipNew}, false},
		"never started": {nil, false},
	} {
		var ev []domain.Event
		for _, at := range c.starts {
			ev = append(ev, ctStarted("F-9001", at))
		}
		ev = append(ev, ctStarted("F-9999", skipOld))
		_, tested, _ := CriterionCoverage(repo, "F-9001", idx.ChargedTo("F-9001", ev))
		if (len(tested) == 1) != c.proves {
			t.Errorf("%s: tested = %v, want proves = %v", name, tested, c.proves)
		}
		if got := CheckCriterionTests(repo, f, nil, ev, idx); c.proves && len(got) != 0 {
			t.Errorf("%s: %s", name, skipDetails(got))
		}
	}
	if idx.Marks[0].Skipped == false {
		t.Error("ChargedTo changed the index it was given")
	}
}

// A child bug marked only in a skipped test proves no criterion of the epic.
// F-0833 crit. 1
func TestSkippedRule_ChildBugDoesNotProveTheEpic(t *testing.T) {
	repo := ctEpicRepo(t, map[string]string{"F-9010": ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[B-9012]].\n"})
	epic := ctFeat("F-9010", domain.StateInDevelopment)
	bug := ctFeat("B-9012", domain.StateDone)
	bug.Parent = "F-9010"
	ev := []domain.Event{ctStarted("F-9010", skipNew)}
	got := skipDetails(CheckCriterionTests(repo, epic, []store.Feature{epic, bug}, ev, ctIdx(skippedMark("B-9012", 4))))
	if !strings.Contains(got, RuleCriterionWithoutTest) || !strings.Contains(got, "a_test.go:4") {
		t.Errorf("findings = %q", got)
	}
}

// A card started before the rule still owes no result line for the marked criterion.
// F-0833 crit. 7
func TestSkippedRule_OldCardKeepsItsMarkedCriteria(t *testing.T) {
	repo := ctRepo(t, "F-9001", oneCriterion)
	f := ctFeat("F-9001", domain.StateInDevelopment)
	got := MarkedCriteria(repo, f, nil, []domain.Event{ctStarted("F-9001", skipOld)}, ctIdx(skippedMark("F-9001", 7, 1)))
	if !slices.Equal(got, []int{1}) {
		t.Errorf("marked = %v, want [1]", got)
	}
}
