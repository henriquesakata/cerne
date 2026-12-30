package app

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var dreamT0 = time.Date(2026, 12, 23, 14, 25, 55, 0, time.UTC)

func dreamEv(at time.Time, entity, typ string, payload map[string]string) domain.Event {
	return domain.Event{ID: at.Format(time.RFC3339Nano) + entity, At: at, EntityID: entity, Type: typ, Payload: payload, Actor: "local"}
}

// oldDreamEvents are the events of a real project before this feature, in
// their real shape: no version, no cost, no size.
func oldDreamEvents() []domain.Event {
	return []domain.Event{
		dreamEv(dreamT0, "dream", "dream.ingested", map[string]string{"accepted": "6", "days": "7", "dropped": "unknown-session: 1", "left_out": "10", "personal": "2", "read": "61", "received": "9", "since": "2026-12-16T14:22:23Z", "until": "2026-12-23T14:22:23Z"}),
		dreamEv(dreamT0.Add(13*time.Hour), "N-0258", "dream.accepted", map[string]string{"dream_proposal": "1", "dream_sessions": "a,b,c", "kind": "new"}),
		dreamEv(dreamT0.Add(13*time.Hour+time.Minute), "N-0014", "dream.accepted", map[string]string{"dream_proposal": "2", "dream_sessions": "a,b,c", "kind": "errata", "target": "N-0014"}),
		dreamEv(dreamT0.Add(14*time.Hour), "dream", "dream.notes_ingested", map[string]string{"accepted": "2", "answered": "4", "dropped": "", "left_out": "37", "notes": "172", "parts": "4", "received": "2"}),
	}
}

// oldDreamQueue is proposals.json of those events: each proposal carries the
// time its collection took, a moment before the event.
func oldDreamQueue(t *testing.T, repo string) {
	t.Helper()
	at := dreamT0.Add(-time.Second)
	var ps []store.DreamProposal
	for i, st := range []string{"accepted", "accepted", "rejected", "rejected", "accepted", "open"} {
		p := store.DreamProposal{N: i + 1, Kind: "new", Status: st, CreatedAt: at}
		if i == 1 {
			p.Kind = "errata"
		}
		if i == 2 {
			p.RejectReason = "too vague"
		}
		ps = append(ps, p)
	}
	for i := 7; i <= 8; i++ {
		ps = append(ps, store.DreamProposal{N: i, Kind: "retire", From: store.DreamFromNotes, Status: store.DreamOpen, CreatedAt: dreamT0.Add(14*time.Hour - time.Second)})
	}
	if err := store.SaveDreamProposals(repo, ps); err != nil {
		t.Fatal(err)
	}
}

// F-0731 crit. 7, 8, 9, 13
func TestDreamPasses_OldEventsShowTheirCountsAndNothingElse(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	oldDreamQueue(t, repo)
	got, err := DreamPasses(repo, oldDreamEvents(), dreamT0.AddDate(0, 0, -1), dreamT0.AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Passes) != 2 {
		t.Fatalf("passes = %+v", got.Passes)
	}
	notes, sess := got.Passes[0], got.Passes[1] // newest first
	want := DreamPassRun{At: dreamT0, Type: "sessions", Read: 61, Received: 9, Queued: 6, Personal: 2,
		Dropped: map[string]int{"unknown-session": 1}, Accepted: 3, Rejected: 2, Open: 1, Cost: DreamCost{State: dreamUnmeasured}}
	if !reflect.DeepEqual(sess, want) {
		t.Errorf("sessions pass = %+v, want %+v", sess, want)
	}
	if notes.Type != "notes" || notes.Read != 172 || notes.Queued != 2 || notes.Open != 2 || notes.Version != "" || notes.Cost.State != dreamUnmeasured {
		t.Errorf("notes pass = %+v", notes)
	}
	// errata: 1 accepted of 1 decided; new: 2 of 4. Under 5 decided: no rate.
	if want := []DreamRate{{Kind: "errata", Accepted: 1}, {Kind: "new", Accepted: 2, Rejected: 2, Open: 1}, {Kind: "retire", Open: 2}}; !reflect.DeepEqual(got.Rates, want) {
		t.Errorf("rates = %+v, want %+v", got.Rates, want)
	}
	if want := []DreamReason{{N: 3, Kind: "new", Reason: "too vague"}}; !reflect.DeepEqual(got.Reasons, want) {
		t.Errorf("reasons = %+v", got.Reasons)
	}
	if got.PerAccepted != nil || got.CostLeftOut != 2 {
		t.Errorf("per accepted = %v, left out %d; want none measured and 2 out", got.PerAccepted, got.CostLeftOut)
	}
}

// F-0731 crit. 8
func TestDreamPasses_ARateFromFiveDecided(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	var ps []store.DreamProposal
	for i, st := range []string{"accepted", "accepted", "accepted", "accepted", "rejected"} {
		ps = append(ps, store.DreamProposal{N: i + 1, Kind: "new", Status: st, CreatedAt: dreamT0.Add(-time.Second)})
	}
	if err := store.SaveDreamProposals(repo, ps); err != nil {
		t.Fatal(err)
	}
	got, err := DreamPasses(repo, oldDreamEvents()[:1], dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour))
	if err != nil || len(got.Rates) != 1 || got.Rates[0].Rate == nil || *got.Rates[0].Rate != 0.8 {
		t.Fatalf("rates = %+v, %v", got.Rates, err)
	}
}

// F-0731 crit. 4
func TestDreamPasses_TwoCollectionsOfOnePassAreOne(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	collect := func(at time.Time, queued, received, answered, dropped string) domain.Event {
		return dreamEv(at, "dream", "dream.notes_ingested", map[string]string{"notes": "172", "parts": "2", "answered": answered,
			"accepted": queued, "received": received, "dropped": dropped, "pass": "p1", "mode": "delegation", "version": "1.0.0", "created_at": at.Format(time.RFC3339Nano)})
	}
	// The second collection reads every answered part again.
	events := []domain.Event{collect(dreamT0, "3", "4", "1", "no-proof: 1"), collect(dreamT0.Add(time.Hour), "2", "7", "2", "already-proposed: 3, no-proof: 2")}
	got, err := DreamPasses(repo, events, dreamT0.Add(-time.Hour), dreamT0.Add(2*time.Hour))
	if err != nil || len(got.Passes) != 1 {
		t.Fatalf("passes = %+v, %v", got.Passes, err)
	}
	p := got.Passes[0]
	if p.Queued != 5 || p.Received != 7 || !reflect.DeepEqual(p.Dropped, map[string]int{"no-proof": 2}) || p.Version != "1.0.0" || !p.At.Equal(dreamT0) {
		t.Errorf("pass = %+v", p)
	}
}

// F-0731 crit. 9
func TestDreamPasses_CostPerAcceptedUsesOnlyMeasuredPassesOfTheirOwn(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	work := func(id string, weighted float64, refs ...string) {
		t.Helper()
		if err := store.SaveWork(repo, store.Work{ID: id, Title: id, State: domain.WorkDone, Refs: refs, CreatedAt: dreamT0, UpdatedAt: dreamT0,
			Cost: &store.WorkCost{Input: 10, Output: 5, Weighted: weighted, MeasuredAt: dreamT0}}); err != nil {
			t.Fatal(err)
		}
	}
	work("W-0001", 1000)
	work("W-0002", 7777)           // open before the pass
	work("W-0003", 9999, "F-0001") // counted on its card
	var events []domain.Event
	var ps []store.DreamProposal
	add := func(i int, extra map[string]string, status string) {
		at := dreamT0.Add(time.Duration(i) * time.Minute)
		payload := map[string]string{"accepted": "1", "received": "1", "read": "3", "created_at": at.Format(time.RFC3339Nano)}
		for k, v := range extra {
			payload[k] = v
		}
		events = append(events, dreamEv(at, "dream", "dream.ingested", payload))
		ps = append(ps, store.DreamProposal{N: i, Kind: "new", Status: status, CreatedAt: at})
	}
	add(1, map[string]string{"mode": "delegation", "work": "W-0001"}, "accepted")
	add(2, map[string]string{"mode": "delegation", "work": "W-0002", "shared": "true"}, "accepted")
	add(3, map[string]string{"mode": "delegation", "work": "W-0003", "shared": "true"}, "accepted")
	add(4, map[string]string{"mode": "delegation", "work": "F-0001", "shared": "true"}, "accepted")
	add(5, map[string]string{"mode": "byo-key", "model": "m-1", "input_tokens": "100", "output_tokens": "10"}, "accepted")
	add(6, map[string]string{"mode": "byo-key", "unmeasured": "no usage"}, "open")
	if err := store.SaveDreamProposals(repo, ps); err != nil {
		t.Fatal(err)
	}
	got, err := DreamPasses(repo, events, dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	api := cost.OldWeighted(cost.Counters{Input: 100, Output: 10})
	var states []string
	for _, p := range got.Passes {
		states = append(states, p.Cost.State+":"+p.Cost.On+strconv.FormatFloat(p.Cost.Weighted, 'f', 0, 64))
	}
	want := []string{"unmeasured:0", "measured:" + strconv.FormatFloat(api, 'f', 0, 64), "card:F-00010", "card:F-00010", "shared:W-00020", "measured:W-00011000"}
	if !reflect.DeepEqual(states, want) {
		t.Errorf("costs = %v, want %v", states, want)
	}
	if got.PerAccepted == nil || *got.PerAccepted != (1000+api)/2 || got.CostLeftOut != 4 {
		t.Errorf("per accepted = %v, left out %d", got.PerAccepted, got.CostLeftOut)
	}
}

// F-0731 crit. 10, 11, 13
func TestDreamResultOf(t *testing.T) {
	since, until := dreamT0.Add(-time.Hour), dreamT0.Add(48*time.Hour)
	if r := DreamResultOf(oldDreamEvents()[:1], since, until); r != nil {
		t.Fatalf("no accept in the period: %+v", r)
	}
	accept := func(h int, note, kind string, extra ...string) domain.Event {
		p := map[string]string{"kind": kind}
		for i := 0; i+1 < len(extra); i += 2 {
			p[extra[i]] = extra[i+1]
		}
		return dreamEv(dreamT0.Add(time.Duration(h)*time.Hour), note, "dream.accepted", p)
	}
	events := []domain.Event{
		accept(1, "N-0001", "new", "notes_out", "0", "notes_in", "1", "chars_before", "0", "chars_after", "100"),
		accept(2, "N-0002", "merge", "target", "N-0003,N-0004,N-0005", "notes_out", "3", "notes_in", "1", "chars_before", "900", "chars_after", "300"),
		accept(3, "N-0006", "retire", "target", "N-0006"),
		accept(4, "N-0007", "supersede", "target", "N-0008"),
		accept(5, "N-0009", "errata", "target", "N-0009"),
		accept(6, "dream", "instruction", "target", "AGENTS.md"),
	}
	want := DreamResult{New: 1, Merged: 3, MergedInto: 1, Retired: 1, Shortened: 1, Errata: 1, Instructions: 1, CharsBefore: 900, CharsAfter: 400, Unsized: 3}
	got := DreamResultOf(events, since, until)
	if got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("result = %+v, want %+v", got, want)
	}
	// The answers of the cards: only those given after the accept count.
	answer := func(h int, card, helped, noise string) domain.Event {
		return dreamEv(dreamT0.Add(time.Duration(h)*time.Hour), card, eventNoteFeedback, map[string]string{"helped": helped, "noise": noise})
	}
	events = append(events,
		answer(0, "F-0009", "N-0001", ""),         // before the accept
		answer(10, "F-0001", "N-0001,N-0002", ""), // one card, two notes
		answer(11, "F-0002", "N-0002", "N-0009"),
		answer(12, "F-0003", "", "N-0006"), // a retired note is not one of them
	)
	got = DreamResultOf(events, since, until)
	if !got.Answered || got.Helped != 2 || got.Noise != 1 {
		t.Errorf("helped/noise = %v %d/%d, want 2/1", got.Answered, got.Helped, got.Noise)
	}
}

// F-0731 crit. 4, 9: two passes on one work (a pass over the notes redone before
// all its parts came in) charge it once; the earlier row says where it is.
func TestDreamPasses_AWorkIsChargedOnce(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	if err := store.SaveWork(repo, store.Work{ID: "W-0001", Title: "w", State: domain.WorkDone, CreatedAt: dreamT0, UpdatedAt: dreamT0,
		Cost: &store.WorkCost{Input: 10, Weighted: 900, MeasuredAt: dreamT0}}); err != nil {
		t.Fatal(err)
	}
	var events []domain.Event
	var ps []store.DreamProposal
	for i, pass := range []string{"first", "second"} {
		at := dreamT0.Add(time.Duration(i) * time.Minute)
		events = append(events, dreamEv(at, "dream", "dream.notes_ingested", map[string]string{"mode": "delegation", "work": "W-0001", "pass": pass,
			"accepted": "1", "received": "1", "created_at": at.Format(time.RFC3339Nano)}))
		ps = append(ps, store.DreamProposal{N: i + 1, Kind: "retire", From: store.DreamFromNotes, Status: store.DreamAccepted, CreatedAt: at})
	}
	if err := store.SaveDreamProposals(repo, ps); err != nil {
		t.Fatal(err)
	}
	got, err := DreamPasses(repo, events, dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour))
	if err != nil || len(got.Passes) != 2 {
		t.Fatalf("passes = %+v, %v", got.Passes, err)
	}
	if last, first := got.Passes[0].Cost, got.Passes[1].Cost; last.State != dreamMeasured || last.Weighted != 900 || first.State != dreamShared || first.On != "W-0001" || first.Weighted != 0 {
		t.Errorf("costs = %+v / %+v", last, first)
	}
	if got.PerAccepted == nil || *got.PerAccepted != 450 || got.CostLeftOut != 0 {
		t.Errorf("per accepted = %v, left out %d; want the work once over both accepts", got.PerAccepted, got.CostLeftOut)
	}
}

// F-0731 crit. 4, 7: the answer of the pass over the sessions collected twice is
// one pass, counted as the one over the notes: every collection queued, the rest
// is the last answer's, once.
func TestDreamPasses_TheSessionsAnswerCollectedTwiceIsOnePass(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	collect := func(at time.Time) domain.Event {
		return dreamEv(at, "dream", "dream.ingested", map[string]string{"pass": "p", "read": "3", "received": "2", "accepted": "1", "personal": "1", "dropped": "no-excerpt: 1"})
	}
	got, err := DreamPasses(repo, []domain.Event{collect(dreamT0), collect(dreamT0.Add(time.Minute))}, dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour))
	if err != nil || len(got.Passes) != 1 {
		t.Fatalf("passes = %+v, %v", got.Passes, err)
	}
	if p := got.Passes[0]; p.Read != 3 || p.Received != 2 || p.Queued != 2 || p.Personal != 1 || p.Dropped["no-excerpt"] != 1 {
		t.Errorf("pass = %+v", p)
	}
}

// F-0731 crit. 7: "still open" only of a work that is open.
func TestDreamPasses_AClosedWorkWithNoCostIsNotOpen(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	if err := store.SaveWork(repo, store.Work{ID: "W-0001", Title: "w", State: domain.WorkAbandoned, CreatedAt: dreamT0, UpdatedAt: dreamT0}); err != nil {
		t.Fatal(err)
	}
	got, err := DreamPasses(repo, []domain.Event{dreamEv(dreamT0, "dream", "dream.ingested", map[string]string{"work": "W-0001"})}, dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour))
	if err != nil || len(got.Passes) != 1 || got.Passes[0].Cost.Reason != "W-0001 was closed with no cost recorded" {
		t.Fatalf("passes = %+v, %v", got.Passes, err)
	}
}

// F-0732 crit. 7: the notes that changed place, with what the cards said of
// them before and after the accept.
func TestDreamResultOf_NotesThatMoved(t *testing.T) {
	since, until := dreamT0.Add(-time.Hour), dreamT0.Add(48*time.Hour)
	answer := func(h int, card, helped, noise string) domain.Event {
		return dreamEv(dreamT0.Add(time.Duration(h)*time.Hour), card, eventNoteFeedback, map[string]string{"helped": helped, "noise": noise})
	}
	move := dreamEv(dreamT0.Add(10*time.Hour), "N-0001", "dream.accepted", map[string]string{"kind": "trigger", "target": "N-0001"})
	events := []domain.Event{
		answer(-30, "F-0001", "", "N-0001"), // before the period: still "before"
		answer(2, "F-0002", "N-0001", ""),
		answer(3, "F-0003", "", "N-0002"), // another note
		move,
	}
	want := DreamResult{Moved: 1, MovedBeforeHelped: 1, MovedBeforeNoise: 1}
	got := DreamResultOf(events, since, until)
	if got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("no answer after: %+v, want %+v", got, want)
	}
	events = append(events, answer(11, "F-0004", "N-0001", ""), answer(12, "F-0005", "", "N-0001"))
	want.MovedAnswered, want.MovedAfterHelped, want.MovedAfterNoise = true, 1, 1
	if got := DreamResultOf(events, since, until); !reflect.DeepEqual(*got, want) {
		t.Fatalf("result = %+v, want %+v", got, want)
	}
}

// F-0736 crit. 7: the cards the checks opened, the ones delivered, and the notes
// retired as in-code after that. A check changes no note: it has no size.
func TestDreamResultOf_Checks(t *testing.T) {
	since, until := dreamT0, dreamT0.Add(48*time.Hour)
	ev := func(h int, id, typ string, p map[string]string) domain.Event {
		return dreamEv(dreamT0.Add(time.Duration(h)*time.Hour), id, typ, p)
	}
	opened := func(h int, card, note string) domain.Event {
		return ev(h, card, "dream.accepted", map[string]string{"kind": "check", "target": note})
	}
	retired := func(h int, note, why string) domain.Event {
		return ev(h, note, "dream.accepted", map[string]string{"kind": "retire", "target": note, "why": why})
	}
	events := []domain.Event{
		opened(1, "F-0001", "N-0001"),
		opened(2, "F-0002", "N-0002"),
		retired(3, "N-0001", "in-code"), // before the card is done: not its doing
		ev(4, "F-0001", "feature.accepted", nil),
		ev(5, "F-0009", "feature.accepted", nil), // another card
		retired(6, "N-0001", "in-code"),
		retired(7, "N-0002", "in-code"),  // its card is not done
		retired(8, "N-0001", "outdated"), // not because of the check
	}
	got := DreamResultOf(events, since, until)
	want := DreamResult{Checks: 2, ChecksDone: 1, RetiredAfterCheck: 1, Retired: 4, Unsized: 4}
	if got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("result = %+v, want %+v", got, want)
	}
	// Delivered in a period with no accept still shows; the card was opened before it.
	got = DreamResultOf(events[:4], dreamT0.Add(3*time.Hour+time.Minute), until)
	if want = (DreamResult{ChecksDone: 1}); got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("a later period = %+v, want %+v", got, want)
	}
}

// F-0736 crit. 7: the note that replaced the one of a delivered check counts.
func TestDreamResultOf_ChecksOfAReplacedNote(t *testing.T) {
	ev := func(h int, id, typ string, p map[string]string) domain.Event {
		return dreamEv(dreamT0.Add(time.Duration(h)*time.Hour), id, typ, p)
	}
	events := []domain.Event{
		ev(1, "F-0001", "dream.accepted", map[string]string{"kind": "check", "target": "N-0001"}),
		ev(2, "N-0001", "note.superseded", map[string]string{"by": "N-0003"}),
		ev(3, "F-0001", "feature.accepted", nil),
		ev(4, "N-0003", "note.superseded", map[string]string{"by": "N-0004"}),
		ev(5, "N-0004", "note.superseded", map[string]string{"by": "N-0003"}), // a loop ends
		ev(6, "N-0004", "dream.accepted", map[string]string{"kind": "retire", "target": "N-0004", "why": "in-code"}),
	}
	if got := DreamResultOf(events, dreamT0, dreamT0.Add(48*time.Hour)); got == nil || got.RetiredAfterCheck != 1 {
		t.Fatalf("result = %+v", got)
	}
}
