package lint

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const marksSpec = "## Objetivo e critérios de aceitação\n\n1. a\n2. b\n3. c\n"

// F-0795 crit. 4, 6
func TestMarkedCriteriaOnlyWhereTheMarkRuleApplies(t *testing.T) {
	dir, f := writeResultFixture(t, domain.StateInDevelopment, marksSpec, "")
	started := func(at time.Time) []domain.Event {
		return []domain.Event{{EntityID: f.ID, Type: "feature.started", At: at}}
	}
	after, before := started(criterionTestSince.Add(time.Hour)), started(criterionTestSince.Add(-time.Hour))
	idx := TestIndex{Files: 1, Marks: []TestMark{{ID: f.ID, Nums: []int{3, 1, 9}}, {ID: "F-0002", Nums: []int{2}}}}
	kid := store.Feature{ID: "F-0002", Parent: f.ID}
	for name, c := range map[string]struct {
		events []domain.Event
		all    []store.Feature
		idx    TestIndex
		want   []int
	}{
		"applies":              {after, []store.Feature{f}, idx, []int{1, 3}},
		"started before":       {before, []store.Feature{f}, idx, nil},
		"no test file":         {after, []store.Feature{f}, TestIndex{}, nil},
		"epic of its children": {after, []store.Feature{f, kid}, idx, nil},
	} {
		if got := MarkedCriteria(dir, f, c.all, c.events, c.idx); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// F-0795 crit. 8
func TestLintOfAClosedCardReadsTheMarkedLine(t *testing.T) {
	line := doclang.MarkedTestLine([]int{1, 2}, doclang.PT)
	dir, f := writeResultFixture(t, domain.StateDone, marksSpec, "## Entrega\n\n"+line+"\n")
	got := evidenceFinding(nil, dir, f)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "criterion(s) 3 (") {
		t.Fatalf("want only criterion 3 charged, got %+v", got)
	}
}

// F-0795 crit. 9: on a live card the line is of an earlier complete.
func TestAnEarlierMarkedLineDoesNotVouchOnALiveCard(t *testing.T) {
	for _, l := range []doclang.Lang{doclang.PT, doclang.EN} {
		dir, f := writeResultFixture(t, domain.StateInDevelopment, marksSpec, doclang.MarkedTestLine([]int{1, 2, 3}, l)+"\n")
		if got := evidenceFinding(nil, dir, f); len(got) != 1 || !strings.Contains(got[0].Detail, "criterion(s) 1, 2, 3 (") {
			t.Errorf("%s: %+v", l, got)
		}
		if got := evidenceFinding(nil, dir, f, 1, 2, 3); len(got) != 0 {
			t.Errorf("%s: marked criteria still charged: %+v", l, got)
		}
	}
}
