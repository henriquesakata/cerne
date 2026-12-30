package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/oslock"
)

var (
	// errQueueWaiting refuses a write on the spot while the requests that came
	// before it cannot be applied: they enter the backend in the order they arrived.
	errQueueWaiting = errors.New("queued requests could not be applied before this write; they stay in the queue")
	// errNoQueued and errNotSetAside refuse a retry or a drop.
	errNoQueued    = errors.New("no such queued request")
	errNotSetAside = errors.New("the queued request is not set aside")
	// errQueuedUnreadable refuses a retry of a file that does not open.
	errQueuedUnreadable = errors.New("the queued request cannot be read; it can only be dropped")
)

// drainQueue applies what waits for the clone at repoDir before a write on the
// spot, after whoever is applying it. An empty queue costs one listing. It
// must run before the clone's lock is taken, which is not reentrant.
func drainQueue(repoDir string) error {
	if err := ownQueue(repoDir, time.Now(), true); err != nil {
		return heldWrite(repoDir, err)
	}
	return nil
}

// heldWrite is the refusal of a write the queue, that failed with err, holds.
func heldWrite(repoDir string, err error) error {
	n, _ := waiting(repoDir)
	return fmt.Errorf("%w (%d queued): %w", errQueueWaiting, n, err)
}

// HoldQueue applies what waits and keeps the queue's lock until release, for a
// write that changes the clone outside the clone's lock and commits all of it
// (import, F-0806): the queue's process, which resets the clone, would wipe
// what it wrote. Release before anything that writes on the spot, which waits
// for this very lock. It may be called again; it lists the queue after
// releasing, as every owner does.
func HoldQueue(repoDir string) (release func(), err error) {
	lock, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		return nil, err
	}
	if err := oslock.Lock(lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	if err := applyPending(repoDir, time.Now()); err != nil {
		_ = lock.Close()
		return nil, heldWrite(repoDir, err)
	}
	return sync.OnceFunc(func() {
		_ = lock.Close()
		// The write stands: a late request that cannot be applied now waits.
		_ = applyQueue(repoDir, time.Now())
	}), nil
}

// retryEvery is the least time between two tries of the queue's own process
// after one that failed from outside.
const retryEvery = time.Minute

// failMark is the file whose time is that of the queue's last failed try.
func failMark(repoDir string) string { return filepath.Join(filepath.Dir(repoDir), "queue.failed") }

func failedLately(repoDir string, now time.Time) bool {
	info, err := os.Stat(failMark(repoDir))
	if err != nil {
		return false
	}
	age := now.Sub(info.ModTime())
	return age >= 0 && age < retryEvery
}

// markFailed records a failed try at now. Best effort: without the mark the
// next call only tries sooner.
func markFailed(repoDir string, now time.Time) {
	if os.WriteFile(failMark(repoDir), nil, 0o600) == nil {
		_ = os.Chtimes(failMark(repoDir), now, now)
	}
}

// setAside is the request code, which must be set aside.
func setAside(repoDir, code string) (queued, error) {
	all, err := readQueue(repoDir)
	if err != nil {
		return queued{}, err
	}
	i := slices.IndexFunc(all, func(r queued) bool { return r.Code == code })
	switch {
	case i < 0:
		return queued{}, fmt.Errorf("%w: %s", errNoQueued, code)
	case all[i].Aside == "":
		return queued{}, fmt.Errorf("%w: %s", errNotSetAside, code)
	}
	return all[i], nil
}

// retryQueued puts a set aside request back in its place in the queue.
func retryQueued(repoDir, code string) error {
	r, err := setAside(repoDir, code)
	if err != nil {
		return err
	}
	if r.Kind == "" {
		return fmt.Errorf("%w: %s", errQueuedUnreadable, code)
	}
	r.Aside = ""
	return saveRequest(r)
}

// dropQueued discards a set aside request.
func dropQueued(repoDir, code string) error {
	r, err := setAside(repoDir, code)
	if err != nil {
		return err
	}
	return os.Remove(r.file)
}
