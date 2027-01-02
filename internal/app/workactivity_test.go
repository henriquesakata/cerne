package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var activityNow = time.Date(2099, 3, 1, 12, 0, 0, 0, time.UTC)

func saveCard(t *testing.T, dir, id, parent string, state domain.FeatureState) {
	t.Helper()
	if err := store.SaveFeature(dir, store.Feature{ID: id, Title: "Card " + id, Parent: parent, State: state}); err != nil {
		t.Fatal(err)
	}
}

func activityOf(t *testing.T, dir string, works []store.Work, signals ...SessionSignal) map[string]WorkActivity {
	t.Helper()
	got, err := ActivityOf(dir, works, signals, activityNow)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// F-0835 crit. 3: the cards are the F-, E-, T- and B- of the refs, once each;
// an epic gives way to its children, at any depth, and a card out of the cycle
// does not count. Only active works answer.
func TestActivityCards(t *testing.T) {
	dir := t.TempDir()
	saveCard(t, dir, "F-0001", "", domain.StateDone)
	saveCard(t, dir, "F-0002", "", domain.StateRejected)
	saveCard(t, dir, "F-0003", "", domain.StateSuperseded)
	saveCard(t, dir, "B-0001", "", domain.StateInDevelopment)
	saveCard(t, dir, "E-0001", "", domain.StateApproved)
	saveCard(t, dir, "T-0001", "E-0001", domain.StateImplemented)
	saveCard(t, dir, "T-0002", "E-0001", domain.StateRejected)
	saveCard(t, dir, "F-0004", "E-0001", domain.StateApproved)
	saveCard(t, dir, "T-0003", "F-0004", domain.StateCandidate)
	saveCard(t, dir, "E-0002", "", domain.StateCandidate) // no child yet: itself
	got := activityOf(t, dir, []store.Work{
		{ID: "W-0001", State: domain.WorkActive, Refs: []string{"F-0001", "T-0001", "E-0001", "F-0002", "F-0003", "B-0001", "D-0001", "F-0099", "E-0002"}},
		{ID: "W-0002", State: domain.WorkActive, Title: "Cita F-0001 só no título"},
		{ID: "W-0003", State: domain.WorkDone, Refs: []string{"F-0001"}},
	})
	if s := fmt.Sprint(got["W-0001"].Cards); s != "[{F-0001 Card F-0001 done} {T-0001 Card T-0001 implemented} {T-0003 Card T-0003 candidate} {B-0001 Card B-0001 in_development} {E-0002 Card E-0002 candidate}]" {
		t.Errorf("W-0001 cards = %s", s)
	}
	if a, ok := got["W-0002"]; !ok || a.Cards == nil || len(a.Cards) != 0 {
		t.Errorf("W-0002 = %+v, %v; want it with no card", a, ok)
	}
	if len(got) != 2 {
		t.Errorf("%d works answered, want the 2 active", len(got))
	}
}

// F-0835 crit. 4: working is a signal less than two hours old.
func TestActivityWorking(t *testing.T) {
	dir := t.TempDir()
	w := []store.Work{{ID: "W-0001", State: domain.WorkActive}}
	for age, want := range map[time.Duration]bool{
		2 * time.Minute: true, 119 * time.Minute: true, 2 * time.Hour: false, 121 * time.Minute: false, 72 * time.Hour: false,
	} {
		at := activityNow.Add(-age)
		a := activityOf(t, dir, w, SessionSignal{Session: "s", Entity: "W-0001", LastSignal: at})["W-0001"]
		if a.LastSignal == nil || !a.LastSignal.Equal(at) || a.Working != want {
			t.Errorf("signal %s ago = %v, working %v; want working %v", age, a.LastSignal, a.Working, want)
		}
	}
	if a := activityOf(t, dir, w)["W-0001"]; a.LastSignal != nil || a.Working {
		t.Errorf("no signal = %+v", a)
	}
}

// F-0835 crit. 5: the signal is the newest of the work's own and of the session
// that opened it while bound to a card the work cites; a session that moved to
// another work, or a stranger on the same card, says nothing of this one.
func TestActivitySignalOwner(t *testing.T) {
	dir := t.TempDir()
	saveCard(t, dir, "F-0001", "", domain.StateInDevelopment)
	saveCard(t, dir, "E-0001", "", domain.StateInDevelopment)
	saveCard(t, dir, "T-0001", "E-0001", domain.StateInDevelopment)
	saveCard(t, dir, "F-0009", "", domain.StateInDevelopment)
	works := []store.Work{
		{ID: "W-0001", State: domain.WorkActive, Session: "tl", Refs: []string{"F-0001", "E-0001"}},
		{ID: "W-0002", State: domain.WorkActive, Session: "other"},
	}
	ago := func(m int) time.Time { return activityNow.Add(-time.Duration(m) * time.Minute) }
	for _, c := range []struct {
		name    string
		signals []SessionSignal
		want    int // minutes; 0 for none
	}{
		{"its own binding", []SessionSignal{{Session: "x", Entity: "W-0001", LastSignal: ago(9)}}, 9},
		{"its opener on a cited card", []SessionSignal{{Session: "tl", Entity: "F-0001", LastSignal: ago(3)}}, 3},
		{"its opener on the child of a cited epic", []SessionSignal{{Session: "tl", Entity: "T-0001", LastSignal: ago(4)}}, 4},
		{"the newest of both", []SessionSignal{{Session: "x", Entity: "W-0001", LastSignal: ago(9)}, {Session: "tl", Agent: "a", Entity: "F-0001", LastSignal: ago(5)}}, 5},
		{"its opener moved to another work", []SessionSignal{{Session: "tl", Entity: "W-0002", LastSignal: ago(1)}}, 0},
		{"its opener on a card it does not cite", []SessionSignal{{Session: "tl", Entity: "F-0009", LastSignal: ago(1)}}, 0},
		{"another session on a cited card", []SessionSignal{{Session: "y", Entity: "F-0001", LastSignal: ago(1)}}, 0},
	} {
		a := activityOf(t, dir, works, c.signals...)["W-0001"]
		if c.want == 0 {
			if a.LastSignal != nil || a.Working {
				t.Errorf("%s: %+v, want no signal", c.name, a)
			}
		} else if a.LastSignal == nil || !a.LastSignal.Equal(ago(c.want)) {
			t.Errorf("%s: signal %v, want %d min ago", c.name, a.LastSignal, c.want)
		}
	}
}

// F-0835 crit. 6, 7: the last journal entry, and the pending handoff only when
// the session that recorded it stopped.
func TestActivityEntryAndHandoff(t *testing.T) {
	dir := t.TempDir()
	works := []store.Work{{ID: "W-0001", State: domain.WorkActive}, {ID: "W-0002", State: domain.WorkActive}, {ID: "W-0003", State: domain.WorkActive}}
	for i, w := range []string{"W-0001", "W-0002"} {
		h := store.Handoff{ID: fmt.Sprintf("HO-000%d", i+1), State: domain.HandoffPending, FromWork: w, FromSession: "abcdef12-3456", CreatedAt: activityNow.Add(-time.Hour)}
		if err := store.SaveHandoff(dir, h); err != nil {
			t.Fatal(err)
		}
	}
	last := activityNow.Add(-time.Minute).Format(time.RFC3339)
	for i, e := range []store.LogEntry{{UTC: activityNow.Add(-3 * time.Hour).Format(time.RFC3339), Text: "primeiro"}, {UTC: last, Text: "último"}} {
		e.Seq, e.RecordedBy = i+1, "agent:session-abcdef12"
		if err := store.SaveLogEntry(dir, "W-0001", e); err != nil {
			t.Fatal(err)
		}
	}
	got := activityOf(t, dir, works)
	if a := got["W-0001"]; a.LastEntry == nil || *a.LastEntry != (LastEntry{last, "último"}) || a.Handoff != "" {
		t.Errorf("the giver goes on: %+v, entry %+v; want its last entry and no handoff", a, a.LastEntry)
	}
	if a := got["W-0002"]; a.LastEntry != nil || a.Handoff != "HO-0002" {
		t.Errorf("the giver stopped: %+v; want HO-0002 and no entry", a)
	}
	if a := got["W-0003"]; a.Handoff != "" {
		t.Errorf("no handoff: %+v", a)
	}
}
