// Package oslock is the operating system's lock on an open file: released when
// the file closes or the process dies, and never taken from a live holder.
package oslock

import "errors"

// ErrHeld is TryLock's answer when another open file holds the lock.
var ErrHeld = errors.New("the file is locked by another process")
