package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/oslock"
)

// atClock sets the clock the queue reads when it settles a request.
func atClock(t *testing.T, at time.Time) *time.Time {
	t.Helper()
	now, old := at, queueNow
	t.Cleanup(func() { queueNow = old })
	queueNow = func() time.Time { return now }
	return &now
}

// applyAt is a queue's process that runs, start to end, at at.
func applyAt(t *testing.T, repoDir string, at time.Time) error {
	t.Helper()
	atClock(t, at)
	return ApplyQueue(repoDir, at)
}

// F-0806 crit. 10, 14: a request waits until it is written, not until its round
// began, and a failed try counts its minute from the failure.
func TestTheClockIsReadWhenARequestIsSettled(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	now := atClock(t, logNow)
	queueHookBeforeRemove = func() { *now = now.Add(5 * time.Second) }
	t.Cleanup(func() { queueHookBeforeRemove = nil })
	mustEnqueueLog(t, repoDir, projDir, "one")
	mustEnqueueLog(t, repoDir, projDir, "two")
	if err := ApplyQueue(repoDir, logNow); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), queueLogFile))
	if err != nil {
		t.Fatal(err)
	}
	var waits []int64
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var o queueOutcome
		if err := json.Unmarshal([]byte(l), &o); err != nil {
			t.Fatal(err)
		}
		waits = append(waits, o.WaitMs)
	}
	if len(waits) != 2 || waits[0] != 5000 || waits[1] != 10000 {
		t.Fatalf("waits = %v", waits)
	}
	mustEnqueueLog(t, repoDir, projDir, "three")
	takeDown(t, origin)
	*now = logNow.Add(3 * time.Minute) // the round starts at logNow and fails here
	if err := ApplyQueue(repoDir, logNow); err == nil {
		t.Fatal("applied with no origin")
	}
	if QueueDue(repoDir, logNow.Add(3*time.Minute+30*time.Second)) {
		t.Fatal("due again 30s after the failure")
	}
}

// F-0806 crit. 13: a request already written when a later one fails is not
// reported as waiting.
func TestApplyNowOfAWrittenRequestWhenALaterOneFails(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "one")
	mustEnqueueLog(t, repoDir, projDir, "two")
	queueHookBeforeRemove = func() {
		queueHookBeforeRemove = nil
		takeDown(t, origin)
	}
	t.Cleanup(func() { queueHookBeforeRemove = nil })
	if err := ApplyNow(repoDir, code); err != nil {
		t.Fatal(err)
	}
}

// F-0806 crit. 11: a drop that arrives in the middle of a retry does not bring
// the discarded request back.
func TestADropDuringARetryStays(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "discarded")
	r := mustReadQueue(t, repoDir)[0]
	r.Aside = "refused"
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	dropped := make(chan error, 1)
	queueHookBeforeSave = func() {
		go func() { dropped <- DropQueued(repoDir, code) }()
		select {
		case err := <-dropped:
			dropped <- err
		case <-time.After(300 * time.Millisecond): // the drop waits for the retry
		}
	}
	t.Cleanup(func() { queueHookBeforeSave = nil })
	if err := RetryQueued(repoDir, code); err != nil {
		t.Fatal(err)
	}
	if err := <-dropped; err != nil {
		t.Fatal(err)
	}
	if _, texts := originState(t, origin); len(texts) != 0 || len(mustReadQueue(t, repoDir)) != 0 {
		t.Fatalf("log = %q, queue = %+v", texts, mustReadQueue(t, repoDir))
	}
}

// F-0806 crit. 11: a retry does not fail as busy while the queue's process is
// at another request.
func TestRetryWhileTheQueueIsBeingApplied(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "again")
	r := mustReadQueue(t, repoDir)[0]
	r.Aside = "refused"
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	owner, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := oslock.Lock(owner); err != nil {
		t.Fatal(err)
	}
	queueHookBeforeWait = func() { _ = owner.Close() }
	t.Cleanup(func() { queueHookBeforeWait = nil })
	if err := RetryQueued(repoDir, code); err != nil {
		t.Fatal(err)
	}
}
