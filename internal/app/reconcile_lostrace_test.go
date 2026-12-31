package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// B-0193: a write that loses the ref swap inside the server lands on the retry,
// on top of the one that won.
func TestReconcileRetriesRaceLostInsideServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /bin/sh for the hook")
	}
	origin, repoDir, projDir, base := reconcileFixture(t)
	defer swapReconcileTiming(t, 4, time.Millisecond)()

	// The hook holds the first push it sees until free exists, so the other
	// writer overtakes it without depending on timing. The count only bounds a
	// hook orphaned by a failed test.
	dir := t.TempDir()
	held, free := filepath.Join(dir, "held"), filepath.Join(dir, "free")
	hook := "#!/bin/sh\ncat >/dev/null\nif mkdir '" + held + "' 2>/dev/null; then\n" +
		"  n=0; while [ ! -e '" + free + "' ] && [ $n -lt 600 ]; do sleep 0.1; n=$((n+1)); done\nfi\n"
	if err := os.MkdirAll(filepath.Join(origin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	release := func() { _ = os.WriteFile(free, nil, 0o644) }
	defer release()

	done := make(chan error, 1)
	go func() {
		changes := []FileChange{{Path: "events/2026-06.ndjson", Content: []byte("mine\n")}}
		_, _, err := ReconcileCommitPush(repoDir, projDir, base, "append mine", changes)
		done <- err
	}()
	for i := 0; ; i++ {
		if _, err := os.Stat(held); err == nil {
			break
		}
		if i == 6000 {
			t.Fatal("the first push never reached the hook")
		}
		time.Sleep(10 * time.Millisecond)
	}
	advanceRemote(t, origin, "events/2026-06.ndjson", "theirs\n")
	release()

	if err := <-done; err != nil {
		t.Fatalf("ReconcileCommitPush: %v", err)
	}
	got, _ := originHas(t, origin, "events/2026-06.ndjson")
	for _, want := range []string{"mine", "theirs"} {
		if !strings.Contains(got, want) {
			t.Fatalf("events %q missing %q", got, want)
		}
	}
}
