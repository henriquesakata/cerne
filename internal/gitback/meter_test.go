package gitback

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// F-0805 crit. 2: clone, push, fetch and ls-remote are one network trip each,
// with the git binary and with go-git; a local git process is git time.
func TestMeterCountsNetworkTrips(t *testing.T) {
	origin, clone1, _ := fixture(t)
	for _, binary := range []bool{true, false} {
		t.Run(map[bool]string{true: "binary", false: "go-git"}[binary], func(t *testing.T) {
			if !binary {
				withoutGitBin(t)
			}
			m := telemetry.StartMeter()
			clone := filepath.Join(t.TempDir(), "clone")
			if err := Clone(origin, clone); err != nil {
				t.Fatal(err)
			}
			if err := Fetch(clone); err != nil {
				t.Fatal(err)
			}
			if err := Push(clone); err != nil {
				t.Fatal(err)
			}
			if _, err := RemoteHeadSHA(clone); err != nil {
				t.Fatal(err)
			}
			if r := m.Stop(); r.Trips != 4 {
				t.Errorf("trips = %d, want 4", r.Trips)
			}
		})
	}
	m := telemetry.StartMeter()
	if _, err := RemoteRefs(origin); err != nil {
		t.Fatal(err)
	}
	if r := m.Stop(); r.Trips != 1 || r.GitMs != 0 {
		t.Errorf("ls-remote: %+v, want one trip and no git time", r)
	}
	m = telemetry.StartMeter()
	for range 3 {
		if _, err := WorktreeChanges(clone1); err != nil {
			t.Fatal(err)
		}
	}
	r := m.Stop()
	if r.Trips != 0 || r.NetMs != 0 || r.GitMs == 0 {
		t.Errorf("three git status: %+v, want git time and no network", r)
	}
}

// F-0805 crit. 2: the wait for the backend lock is measured where it happens,
// with no operation open.
func TestMeterLockWait(t *testing.T) {
	path := LockPath(filepath.Join(t.TempDir(), "repo"))
	release, err := acquireLock(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	m := telemetry.StartMeter()
	if err := WithLockWait(path, 50*time.Millisecond, func() error { return nil }); !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("err = %v", err)
	}
	// a lower bound only: the wait cannot end before the deadline
	if r := m.Stop(); r.LockMs < 50 || r.WaitMs != 0 {
		t.Errorf("lock %d ms, wait %d ms, want 50 or more and 0", r.LockMs, r.WaitMs)
	}
}
