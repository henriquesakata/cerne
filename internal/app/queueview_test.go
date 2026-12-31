package app

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// F-0806 crit. 11: the list says what each request writes, its text, and why
// one was set aside.
func TestQueuedRequests(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "say this")
	card := cardFixture(t, repoDir)
	if _, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "nothing", nil, logNow); err != nil {
		t.Fatal(err)
	}
	r := mustReadQueue(t, repoDir)[1]
	r.Aside = "why not"
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	got, err := QueuedRequests(repoDir)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0].What != "work log on W-0001" || got[0].Text != "say this" || got[0].Aside != "" || !got[0].At.Equal(logNow) {
		t.Fatalf("first = %+v", got[0])
	}
	if got[1].What != "learnings skip of F-0001" || got[1].Text != "nothing" || got[1].Aside != "why not" {
		t.Fatalf("second = %+v", got[1])
	}
}

// F-0806 crit. 12: what waits counts as done; what was set aside does not.
func TestWaitingRequestsCountAsDone(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	card := cardFixture(t, repoDir)
	pending := func() []string {
		t.Helper()
		rep, err := Learnings(repoDir, LearningsOpts{Feature: card})
		if err != nil {
			t.Fatal(err)
		}
		return listedIDs(rep)
	}
	if got := pending(); !slices.Equal(got, []string{card}) {
		t.Fatalf("before = %v", got)
	}
	if _, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "r", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := pending(); len(got) != 0 {
		t.Fatalf("asked again for %v", got)
	}
	mustEnqueueLog(t, repoDir, projDir, "queued text")
	if got := QueuedLogText(repoDir, "W-0001"); !strings.Contains(got, "queued text") || !strings.Contains(got, "queued "+mustReadQueue(t, repoDir)[1].Code) {
		t.Fatalf("queued log = %q", got)
	}
	for _, r := range mustReadQueue(t, repoDir) {
		r.Aside = "refused"
		if err := saveRequest(r); err != nil {
			t.Fatal(err)
		}
	}
	if got := pending(); !slices.Equal(got, []string{card}) {
		t.Fatalf("a set aside skip counted: %v", got)
	}
	if got := QueuedLogText(repoDir, "W-0001"); got != "" {
		t.Fatalf("a set aside entry is shown as queued: %q", got)
	}
}

// F-0806 crit. 10: a call opens the queue's process only when something waits
// and no try failed within the last minute.
func TestQueueDue(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	if QueueDue(repoDir, logNow) {
		t.Fatal("due with an empty queue")
	}
	mustEnqueueLog(t, repoDir, projDir, "x")
	if !QueueDue(repoDir, logNow) {
		t.Fatal("not due with a request waiting")
	}
	MarkQueueFailed(repoDir, logNow)
	if QueueDue(repoDir, logNow.Add(30*time.Second)) || !QueueDue(repoDir, logNow.Add(2*time.Minute)) {
		t.Fatal("the failed try does not hold the next one for a minute")
	}
}

// F-0806 crit. 11, 13: a try asked for happens now, whatever the mark says, and
// a refusal is told.
func TestRetryTriesNow(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "x")
	r := mustReadQueue(t, repoDir)[0]
	r.Aside = "once"
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	MarkQueueFailed(repoDir, time.Now())
	if err := RetryQueued(repoDir, code); err != nil {
		t.Fatal(err)
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"x"}) {
		t.Fatalf("log = %q, want it applied now", texts)
	}
	mustEnqueueLog(t, repoDir, projDir, "y")
	closeWorkElsewhere(t, origin, "W-0001")
	code = mustReadQueue(t, repoDir)[0].Code
	if err := ApplyNow(repoDir, code); err == nil || !strings.Contains(err.Error(), ErrLogWorkClosed.Error()) || !strings.Contains(err.Error(), code) {
		t.Fatalf("err = %v, want the refusal of %s", err, code)
	}
}
