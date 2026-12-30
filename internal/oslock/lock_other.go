//go:build !windows

package oslock

import (
	"errors"
	"os"
	"syscall"
)

// TryLock takes an exclusive flock on f without waiting; a lock another open
// file holds is ErrHeld. flock locks belong to the open file, so two opens in
// one process exclude each other too.
func TryLock(f *os.File) error {
	err := flock(f, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrHeld
	}
	return err
}

// Lock is TryLock that waits for the lock.
func Lock(f *os.File) error {
	return flock(f, syscall.LOCK_EX)
}

// flock retries what a signal interrupted, as Go's own filelock does: the Go
// runtime sends signals to its threads at any time.
func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); err != syscall.EINTR {
			return err
		}
	}
}
