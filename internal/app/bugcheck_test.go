package app

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// raceSetup is two machines of one project and a bug an agent found, known to both.
func raceSetup(t *testing.T) (a, b promoting, id string) {
	t.Helper()
	promoteSetup(t)
	t.Setenv("CERNE_ACTOR", "agent")
	base, own := newLinkedOwner(t, "platform rule"), newLinkedOwner(t, "timeouts everywhere")
	a = newPromoting(t, own, base)
	body := spectmpl.BugBodyIn(doclang.PT, "breaks at save", "1. save", "saves × crashes", "standard")
	a.on(t, func() {
		f, err := CreateBugWithSpec(a.repo, a.dir, "Save crashes", "", "", []string{"code"}, []string{"store"}, nil, body, false, "", "", "", DocAuthor{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		id = f.ID
	})
	return a, newPromoting(t, own, base), id
}

var checkRuns int

func check(verdict string) BugCheck {
	checkRuns++ // the same report does not vote twice (F-0802)
	return BugCheck{Verdict: verdict, Source: "the spec", Report: "ran it, run " + strconv.Itoa(checkRuns) + "\n"}
}

// verifyWhile runs a's check and, between its fetch and its push, b's.
func verifyWhile(t *testing.T, a, b promoting, id, mine, theirs string) (res BugCheckResult, err error) {
	t.Helper()
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		b.on(t, func() {
			if _, err := VerifyBug(b.repo, b.dir, id, check(theirs)); err != nil {
				t.Error(err)
			}
		})
	}
	defer func() { reconcileHookBeforePush = nil }()
	a.on(t, func() { res, err = VerifyBug(a.repo, a.dir, id, check(mine)) })
	return res, err
}

func verdictsOf(t *testing.T, repo, id string) (out []string) {
	t.Helper()
	checks, err := bugChecks(repo, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		out = append(out, c["verdict"])
	}
	return out
}

// F-0789 crit. 2, 4: a check that lands between the approval's fetch and its
// push stops the approval, which is judged again on the new tip.
func TestVerifyBugRaceAgainstAnApproval(t *testing.T) {
	for _, theirs := range []string{verdictNotABug, VerdictUnsure} {
		t.Run(theirs, func(t *testing.T) {
			a, b, id := raceSetup(t)
			res, err := verifyWhile(t, a, b, id, VerdictConfirmed, theirs)
			if err != nil || res.Approved || res.Held == "" {
				t.Fatalf("result = %+v, %v; want held", res, err)
			}
			f, err := store.LoadFeature(a.repo, id)
			if got := verdictsOf(t, a.repo, id); err != nil || f.State != domain.StateCandidate || len(got) != 2 || got[0] != theirs || got[1] != VerdictConfirmed {
				t.Errorf("state = %s, checks = %v, %v", f.State, got, err)
			}
		})
	}
}

// F-0789 crit. 2: the other way round, the late check is of a card that is no
// longer a candidate.
func TestVerifyBugRaceAfterAnApproval(t *testing.T) {
	a, b, id := raceSetup(t)
	_, err := verifyWhile(t, a, b, id, verdictNotABug, VerdictConfirmed)
	if !errors.Is(err, ErrBugCheck) {
		t.Fatalf("late not-a-bug: %v", err)
	}
	f, lerr := store.LoadFeature(a.repo, id)
	if got := verdictsOf(t, a.repo, id); lerr != nil || f.State != domain.StateApproved || len(got) != 1 {
		t.Errorf("state = %s, checks = %v, %v", f.State, got, lerr)
	}
}

// F-0789: when every round loses the race, the error says what to do.
func TestVerifyBugRaceRunsOut(t *testing.T) {
	a, b, id := raceSetup(t)
	reconcileHookBeforePush = func(int) {
		mine := reconcileHookBeforePush
		reconcileHookBeforePush = nil
		defer func() { reconcileHookBeforePush = mine }()
		b.on(t, func() {
			if _, err := VerifyBug(b.repo, b.dir, id, check(VerdictUnsure)); err != nil {
				t.Error(err)
			}
		})
	}
	defer func() { reconcileHookBeforePush = nil }()
	var err error
	a.on(t, func() { _, err = VerifyBug(a.repo, a.dir, id, check(verdictNotABug)) })
	if !errors.Is(err, ErrBugCheck) || !strings.Contains(err.Error(), "run the command again") {
		t.Fatalf("err = %v", err)
	}
}
