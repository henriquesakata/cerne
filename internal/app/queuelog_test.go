package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/oslock"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

func queueNumbers(t *testing.T, repoDir string) *QueueTimes {
	t.Helper()
	got, err := CallSpeed(filepath.Dir(repoDir), repoDir, time.Time{}, logNow.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got.Queue
}

// F-0806 crit. 14: how long requests waited, how many were tried more than
// once and how many were set aside.
func TestQueueTimes(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	if got := queueNumbers(t, repoDir); got != nil {
		t.Fatalf("numbers with no queue = %+v", got)
	}
	mustEnqueueLog(t, repoDir, projDir, "one")
	if err := ApplyQueue(repoDir, logNow.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	mustEnqueueLog(t, repoDir, projDir, "two")
	up := takeDown(t, origin)
	if err := ApplyQueue(repoDir, logNow.Add(time.Second)); err == nil {
		t.Fatal("applied with no origin")
	}
	up()
	if err := ApplyQueue(repoDir, logNow.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	mustEnqueueLog(t, repoDir, projDir, "three")
	closeWorkElsewhere(t, origin, "W-0001")
	if err := ApplyQueue(repoDir, logNow.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	want := QueueTimes{Written: 2, Median: 121000, P90: 240000, Retried: 1, SetAside: 1}
	if got := queueNumbers(t, repoDir); got == nil || *got != want {
		t.Fatalf("numbers = %+v, want %+v", got, want)
	}
	// numbers and fixed names only: no code, id or text
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), queueLogFile))
	var line map[string]any
	if err := json.Unmarshal(raw[:bytes.IndexByte(raw, 10)], &line); err != nil {
		t.Fatal(err)
	}
	if len(line) != 4 || line["kind"] != "worklog" || line["wait_ms"] != 2000.0 || line["tries"] != 1.0 {
		t.Fatalf("line = %v", line)
	}
}

// F-0806 crit. 14: waiting for the queue's lock is cerne's own time, never
// network.
func TestWaitForTheQueueLockIsLockTime(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "another owner's")
	file := mustReadQueue(t, repoDir)[0].file
	owner, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := oslock.Lock(owner); err != nil {
		t.Fatal(err)
	}
	queueHookBeforeWait = func() {
		go func() {
			time.Sleep(20 * time.Millisecond) // a floor: load only makes it longer
			_ = os.Remove(file)
			_ = owner.Close()
		}()
	}
	t.Cleanup(func() { queueHookBeforeWait = nil })
	meter := telemetry.StartMeter()
	if err := drainQueue(repoDir); err != nil {
		t.Fatal(err)
	}
	if m := meter.Stop(); m.LockMs < 20 || m.NetMs != 0 || m.WaitMs != 0 {
		t.Fatalf("measures = %+v", m)
	}
}
