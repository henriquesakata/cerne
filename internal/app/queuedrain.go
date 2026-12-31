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
	// ErrQueueWaiting refuses a write on the spot while the requests that came
	// before it cannot be applied: they enter the backend in the order they arrived.
	ErrQueueWaiting = errors.New("queued requests could not be applied before this write; they stay in the queue")
	// errNoQueued and errNotSetAside refuse a retry or a drop.
	errNoQueued    = errors.New("no such queued request")
	errNotSetAside = errors.New("the queued request is not set aside")
	// errQueuedUnreadable refuses a retry of a file that does not open.
	errQueuedUnreadable = errors.New("the queued request cannot be read; it can only be dropped")
	errQueueBusy        = errors.New("the queue is being applied now; try again in a moment")
	// ErrAlreadyWritten is DropQueued's answer for a request the backend
	// already has: it left the queue, and nothing was discarded.
	ErrAlreadyWritten = errors.New("the request had already been written to the backend")
	errQueuedRefused  = errors.New("the backend refused the queued request; it is set aside")
)

// drainQueue applies what waits for the clone at repoDir before a write on the
// spot, after whoever is applying it. An empty queue costs one listing. It
// must run before the clone's lock is taken, which is not reentrant. The index
// is left to the write that follows: indexDrained, which the caller defers,
// covers a write that fails after a request was written, and is a no-op after
// one that landed.
func drainQueue(repoDir string) (indexDrained func(), err error) {
	applied, err := ownQueue(repoDir, true)
	indexDrained = func() {
		if applied {
			refreshIndex(repoDir, true)
		}
	}
	if err != nil {
		err = heldWrite(repoDir, err)
	}
	return indexDrained, err
}

// heldWrite is the refusal of a write the queue, that failed with err, holds.
// It advises no drop: what failed is mostly the network or the clone, and then
// the requests only wait.
func heldWrite(repoDir string, err error) error {
	n, _ := waiting(repoDir)
	return fmt.Errorf("%w; run the same command again once the cause at the end is fixed, such as the network being back ('cerne queue' lists them; %d queued): %w",
		ErrQueueWaiting, n, err)
}

// heldError is the failure of the request that holds the queue.
type heldError struct {
	code, what string
	err        error
}

func (e *heldError) Error() string {
	return "request " + e.code + " (" + e.what + "): " + e.err.Error()
}
func (e *heldError) Unwrap() error { return e.err }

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
	if err := waitForQueue(lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	applied, err := applyPending(repoDir)
	if applied {
		refreshIndex(repoDir, true)
	}
	if err != nil {
		_ = lock.Close()
		return nil, heldWrite(repoDir, err)
	}
	return sync.OnceFunc(func() {
		_ = lock.Close()
		// The write stands: a late request that cannot be applied now waits.
		_ = ApplyQueue(repoDir, time.Now())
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

// MarkQueueFailed records a failed try at now: the queue's process is not
// opened again for a minute. Best effort: without the mark the next call only
// tries sooner.
func MarkQueueFailed(repoDir string, now time.Time) {
	if os.WriteFile(failMark(repoDir), nil, 0o600) == nil {
		_ = os.Chtimes(failMark(repoDir), now, now)
	}
}

// queuedByCode is the request code.
func queuedByCode(repoDir, code string) (queued, error) {
	all, err := readQueue(repoDir)
	if err != nil {
		return queued{}, err
	}
	i := slices.IndexFunc(all, func(r queued) bool { return r.Code == code })
	if i < 0 {
		return queued{}, fmt.Errorf("%w: %s", errNoQueued, code)
	}
	return all[i], nil
}

// RetryQueued puts a set aside request back in its place in the queue and
// tries it now.
func RetryQueued(repoDir, code string) error {
	if err := putBack(repoDir, code); err != nil {
		return err
	}
	return ApplyNow(repoDir, code)
}

// putBack is the retry's read and write, one step for a drop.
func putBack(repoDir, code string) error {
	unlock, err := lockQueueFiles(repoDir)
	if err != nil {
		return err
	}
	defer unlock()
	r, err := queuedByCode(repoDir, code)
	switch {
	case err != nil:
		return err
	case r.Aside == "":
		return fmt.Errorf("%w: %s", errNotSetAside, code)
	case r.Kind == "":
		return fmt.Errorf("%w: %s", errQueuedUnreadable, code)
	}
	r.Aside = ""
	if queueHookBeforeSave != nil {
		queueHookBeforeSave()
	}
	return saveRequest(r)
}

// DropQueued discards a request, waiting or set aside, while no one applies the
// queue, and applies nothing: a drop answers without the network. One the
// backend already has (its process died before removing it) is taken out all
// the same, with ErrAlreadyWritten. What is left
// is due at once to the queue's process, which whoever asked opens.
func DropQueued(repoDir, code string) error {
	lock, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if queueHookBeforeDrop != nil {
		queueHookBeforeDrop()
	}
	if err := oslock.TryLock(lock); errors.Is(err, oslock.ErrHeld) {
		return fmt.Errorf("%w: %s", errQueueBusy, code)
	} else if err != nil {
		return err
	}
	unlock, err := lockQueueFiles(repoDir)
	if err != nil {
		return err
	}
	defer unlock()
	// Looked up under the locks: one its owner just wrote is not dropped, and a
	// retry does not save one back.
	r, err := queuedByCode(repoDir, code)
	if err != nil {
		return err
	}
	// A clone that cannot be read does not keep a request from being dropped.
	written, _ := inBackend(repoDir, r)
	// The failed try the drop answers no longer holds back the next one.
	_ = os.Remove(failMark(repoDir))
	if err := os.Remove(r.file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if written {
		return fmt.Errorf("%w: %s", ErrAlreadyWritten, code)
	}
	return nil
}
