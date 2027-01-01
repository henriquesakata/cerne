package gitback

import (
	"path/filepath"
	"testing"
)

// F-0822 crit. 7: each lock taken is counted, so what was read before it is
// read again.
func TestLockCountGrowsWithEachLockTaken(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "repo.lock")
	before := LockCount()
	for range 2 {
		if err := WithLock(lock, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if got := LockCount() - before; got != 2 {
		t.Fatalf("locks counted: %d", got)
	}
}

// F-0826 crit. 3: moving a clone to another commit is counted too: under one
// lock a reset replaces what was read after it was taken.
func TestLockCountGrowsWithEachReset(t *testing.T) {
	dir := dirtyRepo(t)
	before := LockCount()
	if err := ResetHard(dir, headOf(t, dir)); err != nil {
		t.Fatal(err)
	}
	if got := LockCount() - before; got != 1 {
		t.Fatalf("resets counted: %d", got)
	}
}
