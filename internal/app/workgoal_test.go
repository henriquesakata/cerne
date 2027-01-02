package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

func goalOf(t *testing.T, repoDir, id string) string {
	t.Helper()
	w, err := store.LoadWork(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	return w.Goal
}

// F-0835 crit. 12: the goal is stored by the start, up to 160 characters; a
// longer one, a line break, an e-mail and a person id are refused and nothing
// is written.
func TestStartWorkGoal(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	max := strings.Repeat("ã", 160)
	w, err := StartWork(repoDir, projDir, "Conduzir a fila", nil, "x", false, nil, "", "  "+max+" ")
	if err != nil {
		t.Fatal(err)
	}
	if got := goalOf(t, repoDir, w.ID); got != max {
		t.Fatalf("goal = %q", got)
	}
	before, _ := gitback.HeadSHA(repoDir)
	for _, bad := range []string{max + "a", "uma\nduas", "uma\rduas", "uma\u2028duas", "a\u202eb", "falar com fulano@example.com", "pessoa 12345678-1234-1234-1234-123456789abc"} {
		if _, err := StartWork(repoDir, projDir, "Outra tarefa distinta", nil, "x", false, nil, "", bad); !errors.Is(err, ErrGoal) {
			t.Errorf("StartWork goal %q: err = %v, want ErrGoal", bad, err)
		}
		if _, err := LinkWorkRefs(repoDir, projDir, w.ID, "", nil, nil, bad); !errors.Is(err, ErrGoal) { // F-0835 crit. 13
			t.Errorf("LinkWorkRefs goal %q: err = %v, want ErrGoal", bad, err)
		}
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("a refused goal wrote to the backend")
	}
}

// F-0835 crit. 12: the start that hands back the session's own work stores the
// goal on it; with none it still writes nothing.
func TestStartWorkGoalOnAdoptedWork(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	t.Setenv("CERNE_SESSION", "sess-goal")
	w, err := StartWork(repoDir, projDir, "Investigar o timeout do push", nil, "", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := gitback.HeadSHA(repoDir)
	again, err := StartWork(repoDir, projDir, "Investigar o timeout do push", nil, "", false, nil, "")
	if err != nil || !again.Adopted {
		t.Fatalf("second start = %+v, %v; want the adopted work", again, err)
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("an adoption with no goal wrote to the backend")
	}
	again, err = StartWork(repoDir, projDir, "Investigar o timeout do push", nil, "", false, nil, "", "push sem travar")
	if err != nil || !again.Adopted || again.ID != w.ID {
		t.Fatalf("third start = %+v, %v; want %s adopted", again, err, w.ID)
	}
	if got := goalOf(t, repoDir, w.ID); got != "push sem travar" || again.Goal != got {
		t.Fatalf("goal stored = %q, returned = %q", got, again.Goal)
	}
}

// F-0835 crit. 13: link sets, replaces and clears the goal, alone or with refs,
// and refuses a closed work; an equal goal writes nothing.
func TestLinkWorkGoal(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", nil, nil, "primeiro"); err != nil {
		t.Fatal(err)
	}
	if got := goalOf(t, repoDir, w); got != "primeiro" {
		t.Fatalf("goal = %q", got)
	}
	if got := eventPayload(t, repoDir, w, "work.goal", "goal"); got != "primeiro" {
		t.Fatalf("event goal = %q", got)
	}
	before, _ := gitback.HeadSHA(repoDir)
	if r, err := LinkWorkRefs(repoDir, projDir, w, "", nil, nil, "primeiro"); err != nil || r.GoalChanged {
		t.Fatalf("same goal = %+v, %v; want a no-op", r, err)
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("an unchanged goal wrote to the backend")
	}
	r, err := LinkWorkRefs(repoDir, projDir, w, "", []string{"F-0002"}, nil, "segundo")
	if err != nil || !r.GoalChanged || r.Handoff != ho {
		t.Fatalf("link = %+v, %v", r, err)
	}
	if wr, hr := refsOf(t, repoDir, w, ho); len(wr) != 2 || len(hr) != 2 || goalOf(t, repoDir, w) != "segundo" {
		t.Fatalf("refs = %v / %v, goal = %q", wr, hr, goalOf(t, repoDir, w))
	}
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", nil, []string{"F-0002"}); err != nil || goalOf(t, repoDir, w) != "segundo" {
		t.Fatalf("a link with no goal changed it: %v, %q", err, goalOf(t, repoDir, w))
	}
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", nil, nil, ""); err != nil || goalOf(t, repoDir, w) != "" {
		t.Fatalf("clearing: %v, goal = %q", err, goalOf(t, repoDir, w))
	}
	if _, err := FinishWork(repoDir, projDir, w, "fim", false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", nil, nil, "tarde"); err == nil || !strings.Contains(err.Error(), "not active") {
		t.Fatalf("closed work: err = %v", err)
	}
}

// F-0835 crit. 14: --from and take inherit the goal of the work before, a take
// of a closed origin included; a goal of its own wins.
func TestGoalIsInherited(t *testing.T) {
	repoDir, projDir, w, ho := hoFixture(t)
	if _, err := LinkWorkRefs(repoDir, projDir, w, "", nil, nil, "herdado"); err != nil {
		t.Fatal(err)
	}
	taken, err := TakeHandoff(repoDir, projDir, t.TempDir(), "", ho, "", "")
	if err != nil || goalOf(t, repoDir, taken.ID) != "herdado" {
		t.Fatalf("take: %v, goal = %q", err, goalOf(t, repoDir, taken.ID))
	}
	from, err := StartWork(repoDir, projDir, "Seguir a operação", nil, "x", false, nil, taken.ID)
	if err != nil || goalOf(t, repoDir, from.ID) != "herdado" {
		t.Fatalf("--from: %v, goal = %q", err, goalOf(t, repoDir, from.ID))
	}
	own, err := StartWork(repoDir, projDir, "Seguir com outro alvo", nil, "x", false, nil, from.ID, "próprio")
	if err != nil || goalOf(t, repoDir, own.ID) != "próprio" {
		t.Fatalf("--from with a goal: %v, goal = %q", err, goalOf(t, repoDir, own.ID))
	}
	ho, err = HandoffWork(repoDir, projDir, own.ID, "brief", "next", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FinishWork(repoDir, projDir, own.ID, "fim", false, ""); err != nil {
		t.Fatal(err)
	}
	late, err := TakeHandoff(repoDir, projDir, t.TempDir(), "", ho, "", "")
	if err != nil || late.OriginState != domain.WorkDone || goalOf(t, repoDir, late.ID) != "próprio" {
		t.Fatalf("take of a closed origin: %v, goal = %q", err, goalOf(t, repoDir, late.ID))
	}
}

// F-0835 crit. 15: two cards and no goal; other kinds of ref are not cards.
func TestGoalMissing(t *testing.T) {
	for _, c := range []struct {
		refs []string
		goal string
		want bool
	}{
		{nil, "", false},
		{[]string{"F-0001", "D-0001", "N-0001", "W-0001"}, "", false},
		{[]string{"F-0001", "B-0001"}, "", true},
		{[]string{"E-0001", "T-0001"}, "x", false},
	} {
		if got := GoalMissing(c.refs, c.goal); got != c.want {
			t.Errorf("GoalMissing(%v, %q) = %v", c.refs, c.goal, got)
		}
	}
}
