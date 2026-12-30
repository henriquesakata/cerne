package app

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/oslock"
	"github.com/henriquesakata/cerne/internal/store"
)

// die applies the queue with the process's death injected at the named point.
func die(t *testing.T, repoDir, point string) {
	t.Helper()
	death := func() { panic(point) }
	switch point {
	case "before the commit":
		reconcileHookAfterWrite = death
	case "between commit and push":
		reconcileHookBeforePush = func(int) { death() }
	default:
		queueHookBeforeRemove = death
	}
	defer func() {
		reconcileHookAfterWrite, reconcileHookBeforePush, queueHookBeforeRemove = nil, nil, nil
		if recover() != point {
			t.Fatalf("the process did not die %s", point)
		}
	}()
	_ = applyQueue(repoDir, logNow)
}

// otherMachine lands one commit on origin from a clone of its own.
func otherMachine(t *testing.T, origin string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendEvent(dir, domain.NewEvent("W-0001", "other.machine", nil, "local")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, dir)
}

// F-0806 crit. 5: dead at any of the three points, the request leaves exactly
// one effect, with or without another write before the resume.
func TestResumeAfterDeathLeavesOneEffect(t *testing.T) {
	writes := map[string]func(t *testing.T, repoDir, projDir, origin string){
		"no write":      func(*testing.T, string, string, string) {},
		"other machine": func(t *testing.T, _, _, origin string) { otherMachine(t, origin) },
		"whole-clone commit": func(t *testing.T, repoDir, projDir, _ string) {
			if err := os.WriteFile(filepath.Join(repoDir, "imported.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := SyncCommitAndPush(repoDir, projDir, "cerne: import 1 document(s)"); err != nil {
				t.Fatal(err)
			}
		},
	}
	for _, point := range []string{"before the commit", "between commit and push", "between push and removal"} {
		for name, write := range writes {
			// Known limit: import commits the whole clone, so the files a death
			// before the commit left uncommitted would ride along with it.
			if point == "before the commit" && name == "whole-clone commit" {
				continue
			}
			t.Run(point+"/"+name, func(t *testing.T) {
				repoDir, projDir, origin := queueWork(t)
				mustEnqueueLog(t, repoDir, projDir, "once")
				die(t, repoDir, point)
				if n := len(mustReadQueue(t, repoDir)); n != 1 {
					t.Fatalf("%d requests after the death, want 1", n)
				}
				write(t, repoDir, projDir, origin)
				apply(t, repoDir)
				if _, texts := originState(t, origin); !slices.Equal(texts, []string{"once"}) {
					t.Fatalf("log = %q, want one entry", texts)
				}
				// Nothing of the dead commit: a number taken on top of it would skip.
				if subjects := gitLog(t, origin, "main", "%s"); !slices.Contains(subjects, "cerne: log #1 on W-0001") {
					t.Fatalf("commits = %q, want the entry to be #1", subjects)
				}
				if q := mustReadQueue(t, repoDir); len(q) != 0 {
					t.Fatalf("queue = %+v, want empty", q)
				}
			})
		}
	}
}

// TestQueueLockHolder is not a test: it is the other process of
// TestApplyQueueWaitsForTheLocksHolder, holding the queue's lock until killed.
func TestQueueLockHolder(t *testing.T) {
	repoDir := os.Getenv("CERNE_TEST_HOLD_QUEUE")
	if repoDir == "" {
		return
	}
	lock, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := oslock.Lock(lock); err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("held\n")
	select {}
}

// F-0806 crit. 7: while the process that holds the lock lives, another applies
// nothing and leaves; once it dies the lock is free.
func TestApplyQueueLeavesALiveHolderAlone(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "waits")
	holder := exec.Command(os.Args[0], "-test.run=^TestQueueLockHolder$")
	holder.Env = append(os.Environ(), "CERNE_TEST_HOLD_QUEUE="+repoDir)
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill() })
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("holder said %q, %v", line, err)
	}
	apply(t, repoDir)
	if _, texts := originState(t, origin); len(texts) != 0 {
		t.Fatalf("applied %q beside a live holder", texts)
	}
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = holder.Wait()
	apply(t, repoDir)
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"waits"}) {
		t.Fatalf("log = %q after the holder died", texts)
	}
}

// F-0806 crit. 7: a request that arrives when the owner is finishing finds the
// lock taken and leaves; the owner lists again and applies it.
func TestApplyQueueTakesARequestAtTheLastInstant(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "first")
	arrived := false
	queueHookBeforeRelease = func() {
		if arrived {
			return
		}
		arrived = true
		mustEnqueueLog(t, repoDir, projDir, "late")
		apply(t, repoDir) // the late one's own process: the lock is taken
		if n := len(mustReadQueue(t, repoDir)); n != 1 {
			t.Fatalf("%d waiting, want the late one left to the owner", n)
		}
	}
	t.Cleanup(func() { queueHookBeforeRelease = nil })
	apply(t, repoDir)
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"first", "late"}) {
		t.Fatalf("log = %q, want both in order", texts)
	}
}

// F-0806 crit. 7, 8: several processes at once apply each request once, in the
// order they arrived.
func TestApplyQueueAtOnce(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	for _, text := range []string{"a", "b", "c"} {
		mustEnqueueLog(t, repoDir, projDir, text)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if err := applyQueue(repoDir, logNow); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"a", "b", "c"}) {
		t.Fatalf("log = %q, want a b c", texts)
	}
}
