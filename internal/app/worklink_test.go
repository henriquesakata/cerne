package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// hoFixture: active W- on F-0001 with a pending handoff; F-0002 exists.
func hoFixture(t *testing.T) (repoDir, projDir, w, ho string) {
	t.Helper()
	repoDir, projDir, _ = newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md")
	seedFeatureInState(t, repoDir, "F-0002", domain.StateApproved, "spec.md", "plan.md")
	wk := startW(t, repoDir, projDir, "Operação longa", []string{"F-0001"})
	ho, err := HandoffWork(repoDir, projDir, wk.ID, "brief", "next", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return repoDir, projDir, wk.ID, ho
}

func refsOf(t *testing.T, repoDir, w, ho string) ([]string, []string) {
	t.Helper()
	wk, err := store.LoadWork(repoDir, w)
	if err != nil {
		t.Fatal(err)
	}
	h, err := store.LoadHandoff(repoDir, ho)
	if err != nil {
		t.Fatal(err)
	}
	return wk.Refs, h.Refs
}

// F-0678 crit. 1, 2: link adds to the work and its pending handoff in one commit
// with the events; unlink removes from both.
func TestLinkWorkRefsAddsAndRemovesOnBoth(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	before, _ := gitback.HeadSHA(repoDir)
	r, err := LinkWorkRefs(repoDir, projDir, w, "", []string{"F-0002"}, nil)
	if err != nil || r.Handoff != ho || !slices.Equal(r.Added, []string{"F-0002"}) {
		t.Fatalf("LinkWorkRefs = %+v, %v", r, err)
	}
	assertOneCommit(t, repoDir, before, "entities/handoffs/"+ho+".json", "entities/works/"+w+".json")
	wr, hr := refsOf(t, repoDir, w, ho)
	want := []string{"F-0001", "F-0002"}
	if !slices.Equal(wr, want) || !slices.Equal(hr, want) {
		t.Fatalf("refs work=%v handoff=%v, want %v", wr, hr, want)
	}
	if countEvents(t, repoDir, ho, "handoff.linked") != 1 || countEvents(t, repoDir, w, "work.linked") != 1 {
		t.Fatal("want one handoff.linked and one work.linked event")
	}
	if a, b := eventPayload(t, repoDir, ho, "handoff.linked", "refs"), eventPayload(t, repoDir, w, "work.linked", "refs"); a != "F-0002" || b != "F-0002" {
		t.Fatalf("linked payload refs = %q / %q, want F-0002", a, b)
	}
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", nil, []string{"F-0001"}); err != nil {
		t.Fatal(err)
	}
	wr, hr = refsOf(t, repoDir, w, ho)
	if !slices.Equal(wr, []string{"F-0002"}) || !slices.Equal(hr, []string{"F-0002"}) {
		t.Fatalf("after unlink work=%v handoff=%v", wr, hr)
	}
	if countEvents(t, repoDir, ho, "handoff.unlinked") != 1 || countEvents(t, repoDir, w, "work.unlinked") != 1 {
		t.Fatal("want one handoff.unlinked and one work.unlinked event")
	}
	if a, b := eventPayload(t, repoDir, ho, "handoff.unlinked", "refs"), eventPayload(t, repoDir, w, "work.unlinked", "refs"); a != "F-0001" || b != "F-0001" {
		t.Fatalf("unlinked payload refs = %q / %q, want F-0001", a, b)
	}
}

// F-0678 crit. 3: an unknown id, or an id in both lists, is refused writing nothing.
func TestLinkWorkRefsRefusals(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	before, _ := gitback.HeadSHA(repoDir)
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", []string{"F-0999"}, nil); err == nil || !strings.Contains(err.Error(), "F-0999") {
		t.Fatalf("unknown id err = %v, want it to name F-0999", err)
	}
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", []string{"F-0002"}, []string{"F-0002"}); err == nil || !strings.Contains(err.Error(), "F-0002") {
		t.Fatalf("both lists err = %v, want it to name F-0002", err)
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("a refusal must not commit")
	}
	wr, hr := refsOf(t, repoDir, w, ho)
	if !slices.Equal(wr, []string{"F-0001"}) || !slices.Equal(hr, []string{"F-0001"}) {
		t.Fatalf("refs changed: %v %v", wr, hr)
	}
}

// F-0678 crit. 4: nothing to change says so and commits nothing.
func TestLinkWorkRefsNoOp(t *testing.T) {
	repoDir, projDir, w, _ := hoFixture(t)
	before, _ := gitback.HeadSHA(repoDir)
	r, err := LinkWorkRefs(repoDir, projDir, w, "", []string{"F-0001"}, []string{"F-0002"})
	if err != nil || len(r.Added)+len(r.Removed) != 0 {
		t.Fatalf("LinkWorkRefs = %+v, %v; want a no-op", r, err)
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("a no-op must not commit")
	}
}

// F-0678 crit. 5: a handoff that is not pending (cancelled, taken or superseded)
// refuses link with ErrHandoffNotPending, writing nothing: the check runs under the lock.
func TestLinkHandoffRefusesNotPending(t *testing.T) {
	for _, state := range []string{"cancelled", "taken", "superseded"} {
		t.Run(state, func(t *testing.T) {
			repoDir, projDir, w, ho := hoFixture(t)
			switch state {
			case "cancelled":
				if err := CancelHandoff(repoDir, projDir, ho, "x"); err != nil {
					t.Fatal(err)
				}
			case "taken":
				if _, err := TakeHandoff(repoDir, projDir, filepath.Dir(repoDir), "s", ho, "", ""); err != nil {
					t.Fatal(err)
				}
			case "superseded":
				if _, err := HandoffWork(repoDir, projDir, w, "b2", "n2", nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := gitback.HeadSHA(repoDir)
			if _, err := LinkHandoff(repoDir, projDir, ho, []string{"F-0002"}, nil); !errors.Is(err, ErrHandoffNotPending) {
				t.Fatalf("err = %v, want ErrHandoffNotPending", err)
			}
			if after, _ := gitback.HeadSHA(repoDir); after != before {
				t.Fatal("a refusal must not commit")
			}
			if wr, _ := refsOf(t, repoDir, w, ho); !slices.Equal(wr, []string{"F-0001"}) {
				t.Fatalf("work refs = %v", wr)
			}
			if state == "superseded" {
				if _, hr := refsOf(t, repoDir, w, "HO-0002"); !slices.Equal(hr, []string{"F-0001"}) {
					t.Fatalf("the newer handoff was edited: %v", hr)
				}
			}
		})
	}
}

// F-0678 crit. 6: work link changes the work (and its pending handoff); a work
// without a handoff changes alone; a work that is not active is refused.
func TestLinkWorkRefsWorkOnlyAndInactive(t *testing.T) {
	repoDir, projDir, _, _ := hoFixture(t)
	solo := startW(t, repoDir, projDir, "Sem passagem", []string{"F-0001"})
	r, err := LinkWorkRefs(repoDir, projDir, solo.ID, "", []string{"F-0002"}, nil)
	if err != nil || r.Handoff != "" || !slices.Equal(r.Added, []string{"F-0002"}) {
		t.Fatalf("LinkWorkRefs = %+v, %v", r, err)
	}
	if _, err := FinishWork(repoDir, projDir, solo.ID, "fim", false, ""); err != nil {
		t.Fatal(err)
	}
	before, _ := gitback.HeadSHA(repoDir)
	if _, err := LinkWorkRefs(repoDir, projDir, solo.ID, "", nil, []string{"F-0001"}); err == nil {
		t.Fatal("a done work must be refused")
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("a refusal must not commit")
	}
}

// F-0678 crit. 5: the pending check is made inside the commit: a link that
// expected HO-0001 on a work whose pending handoff is now HO-0002 (or none) is
// refused, whatever its caller saw before taking the lock.
func TestLinkWorkRefsExpectedHandoffMustStillBePending(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	if _, err := HandoffWork(repoDir, projDir, w, "b2", "n2", nil, nil); err != nil {
		t.Fatal(err)
	}
	before, _ := gitback.HeadSHA(repoDir)
	if _, err := LinkWorkRefs(repoDir, projDir, w, ho, []string{"F-0002"}, nil); !errors.Is(err, ErrHandoffNotPending) {
		t.Fatalf("superseded: err = %v, want ErrHandoffNotPending", err)
	}
	if err := CancelHandoff(repoDir, projDir, "HO-0002", "x"); err != nil {
		t.Fatal(err)
	}
	before, _ = gitback.HeadSHA(repoDir)
	if _, err := LinkWorkRefs(repoDir, projDir, w, "HO-0002", []string{"F-0002"}, nil); !errors.Is(err, ErrHandoffNotPending) {
		t.Fatalf("cancelled: err = %v, want ErrHandoffNotPending", err)
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("a refusal must not commit")
	}
}

// F-0678 crit. 3: --ref ids are canonicalised like --unlink ones: lower case
// works, and a repeated id is added once (one event with refs=F-0002).
func TestLinkWorkRefsCanonicalisesAndDedupes(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	r, err := LinkWorkRefs(repoDir, projDir, w, "", []string{"f-0002", "F-0002", " f-0002 "}, nil)
	if err != nil || !slices.Equal(r.Added, []string{"F-0002"}) {
		t.Fatalf("LinkWorkRefs = %+v, %v", r, err)
	}
	if wr, hr := refsOf(t, repoDir, w, ho); !slices.Equal(wr, []string{"F-0001", "F-0002"}) || !slices.Equal(hr, wr) {
		t.Fatalf("refs %v %v", wr, hr)
	}
	if got := eventPayload(t, repoDir, ho, "handoff.linked", "refs"); got != "F-0002" {
		t.Fatalf("event refs = %q, want F-0002", got)
	}
}
