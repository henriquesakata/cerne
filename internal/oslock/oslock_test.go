package oslock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// F-0806 crit. 7: the lock cannot be taken while its holder has it open, and
// closing the file releases it.
func TestTryLockExcludesUntilClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	a, b := open(), open()
	defer func() { _ = b.Close() }()
	if err := TryLock(a); err != nil {
		t.Fatalf("first TryLock: %v", err)
	}
	if err := TryLock(b); !errors.Is(err, ErrHeld) {
		t.Fatalf("second TryLock = %v, want ErrHeld", err)
	}
	_ = a.Close()
	if err := Lock(b); err != nil {
		t.Fatalf("Lock after close: %v", err)
	}
}
