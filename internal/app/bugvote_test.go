package app

import (
	"errors"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func vote(verdict string, kv ...string) map[string]string {
	m := map[string]string{"verdict": verdict}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

// F-0802 crit. 1: the 20 cells. A confirmed approves only where the situation
// is to check, or to complete with a report that changed.
func TestFoldChecksTable(t *testing.T) {
	handles := func(id string) bool { return id == "F-0001" }
	const approves = bugSituation(-1)
	nab, confirmed, unsure := vote(verdictNotABug), vote(VerdictConfirmed), vote(VerdictUnsure, "digest", "d1")
	handled := vote(verdictNotABug, "handled_by", "F-0001")
	rows := []struct {
		name    string
		history []map[string]string
		// confirmed, not-a-bug, handled, unsure
		want [4]bugSituation
	}{
		{"check", nil, [4]bugSituation{approves, bugSecondVote, bugToReject, bugToComplete}},
		{"complete", []map[string]string{unsure}, [4]bugSituation{bugToComplete, bugSecondVote, bugToReject, bugDisputed}},
		{"second vote", []map[string]string{nab}, [4]bugSituation{bugDisputed, bugToReject, bugToReject, bugDisputed}},
		{"reject", []map[string]string{nab, nab}, [4]bugSituation{bugDisputed, bugToReject, bugToReject, bugDisputed}},
		{"person", []map[string]string{nab, confirmed}, [4]bugSituation{bugDisputed, bugDisputed, bugDisputed, bugDisputed}},
	}
	columns := []map[string]string{confirmed, nab, handled, unsure}
	for _, r := range rows {
		for i, in := range columns {
			before := foldChecks(r.history, handles)
			if r.want[i] == approves {
				if before.at != bugToCheck {
					t.Errorf("%s + confirmed: situation %d does not approve", r.name, before.at)
				}
				continue
			}
			got := foldChecks(append(r.history[:len(r.history):len(r.history)], in), handles).at
			if got != r.want[i] {
				t.Errorf("%s + column %d = %d, want %d", r.name, i, got, r.want[i])
			}
		}
	}
}

// F-0802 crit. 1, 2: what the fold keeps for the step, and a cited card that
// stopped handling the defect leaves a plain not-a-bug.
func TestFoldChecksDetails(t *testing.T) {
	gone := func(string) bool { return false }
	handled := vote(verdictNotABug, "handled_by", "F-0001")
	if f := foldChecks([]map[string]string{handled}, gone); f.at != bugSecondVote || f.card != "" {
		t.Errorf("cited card gone = %+v, want a second vote", f)
	}
	if f := foldChecks([]map[string]string{handled}, func(string) bool { return true }); f.at != bugToReject || f.card != "F-0001" {
		t.Errorf("handled = %+v", f)
	}
	u := vote(VerdictUnsure, "digest", "d1")
	if f := foldChecks([]map[string]string{u, vote(VerdictConfirmed)}, gone); f.at != bugToComplete || f.digest != "d1" {
		t.Errorf("held confirmed = %+v", f)
	}
	if f := foldChecks([]map[string]string{u, u}, gone); f.at != bugDisputed || !f.twice {
		t.Errorf("two unsure = %+v", f)
	}
	if f := foldChecks([]map[string]string{vote(verdictNotABug), u}, gone); f.at != bugDisputed || f.twice {
		t.Errorf("disagreement = %+v", f)
	}
	// An approval a confirmed gave, later undone, leaves the situation.
	if f := foldChecks([]map[string]string{vote(VerdictConfirmed)}, gone); f.at != bugToCheck {
		t.Errorf("confirmed alone = %+v", f)
	}
}

// F-0802 crit. 5: only an agent ending a candidate bug reads the remote tip.
func TestEndsCandidateBug(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "agent")
	a, _, bug := raceSetup(t)
	a.on(t, func() {
		feature := store.Feature{ID: "F-0001", State: domain.StateCandidate}
		if err := store.SaveFeature(a.repo, feature); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct {
			id     string
			action domain.Action
			src    actSource
			actor  string
			want   bool
		}{
			"agent reject":    {bug, domain.ActionReject, srcCLI, "agent", true},
			"agent supersede": {bug, domain.ActionSupersede, srcCLI, "agent", true},
			"agent approve":   {bug, domain.ActionApprove, srcCLI, "agent", false},
			"person":          {bug, domain.ActionReject, srcCLI, "human", false},
			"screen":          {bug, domain.ActionReject, srcUI, "agent", false},
			"not a bug":       {"F-0001", domain.ActionReject, srcCLI, "agent", false},
		} {
			t.Setenv("CERNE_ACTOR", c.actor)
			if got := endsCandidateBug(a.repo, a.dir, c.id, c.action, c.src); got != c.want {
				t.Errorf("%s = %v, want %v", name, got, c.want)
			}
		}
	})
}

// F-0802 crit. 5: a clone that saw no check does not reject what the other one
// left to a person.
func TestStaleCloneDoesNotReject(t *testing.T) {
	a, b, id := raceSetup(t)
	a.on(t, func() {
		for _, verdict := range []string{verdictNotABug, VerdictConfirmed} {
			if _, err := VerifyBug(a.repo, a.dir, id, check(verdict)); err != nil {
				t.Fatal(err)
			}
		}
	})
	b.on(t, func() {
		if got := verdictsOf(t, b.repo, id); len(got) != 0 {
			t.Fatalf("the stale clone already has %v", got)
		}
		_, err := TransitionFeature(b.repo, b.dir, id, domain.ActionReject, "", "x", nil)
		if !errors.Is(err, ErrHumanGate) {
			t.Fatalf("err = %v, want the lock", err)
		}
	})
}
