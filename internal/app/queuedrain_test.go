package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/oslock"
	"github.com/henriquesakata/cerne/internal/store"
)

// takeDown makes origin unreachable and returns what brings it back.
func takeDown(t *testing.T, origin string) func() {
	t.Helper()
	if err := os.Rename(origin, origin+".away"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Rename(origin+".away", origin); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0806 crit. 8: both entries of a write on the spot apply the queue first,
// and fail with it when the network is down, saying how many wait.
func TestWriteOnTheSpotDrainsTheQueue(t *testing.T) {
	entries := map[string]func(repoDir, projDir string) error{
		"mutation": func(repoDir, projDir string) error {
			_, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "on the spot", 0, logNow)
			return err
		},
		"reconcile": func(repoDir, projDir string) error {
			_, _, _, err := ReconcileCommitPushMutate(repoDir, projDir, "", "cerne: push", []FileChange{{Path: "note.txt", Content: []byte("x")}}, nil)
			return err
		},
	}
	for name, write := range entries {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, origin := queueWork(t)
			mustEnqueueLog(t, repoDir, projDir, "queued one")
			mustEnqueueLog(t, repoDir, projDir, "queued two")
			up := takeDown(t, origin)
			err := write(repoDir, projDir)
			if !errors.Is(err, ErrQueueWaiting) || !strings.Contains(err.Error(), "2 queued") {
				t.Fatalf("err = %v, want the refusal naming 2 requests", err)
			}
			if n := len(mustReadQueue(t, repoDir)); n != 2 {
				t.Fatalf("%d waiting, want 2", n)
			}
			up()
			if err := write(repoDir, projDir); err != nil {
				t.Fatal(err)
			}
			_, texts := originState(t, origin)
			if len(texts) < 2 || !slices.Equal(texts[:2], []string{"queued one", "queued two"}) {
				t.Fatalf("log = %q, want the queued ones first", texts)
			}
		})
	}
}

// F-0806 crit. 5, 8: a write on the spot after a death between commit and push
// applies the request itself, once.
func TestWriteOnTheSpotAfterADeath(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "once")
	die(t, repoDir, "between commit and push")
	if _, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "on the spot", 0, logNow); err != nil {
		t.Fatal(err)
	}
	apply(t, repoDir)
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"once", "on the spot"}) {
		t.Fatalf("log = %q", texts)
	}
}

// closeWorkElsewhere abandons work from another machine, which the request's
// check on the local copy has not seen.
func closeWorkElsewhere(t *testing.T, origin, work string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "closer")
	if err := gitback.Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	w, err := store.LoadWork(dir, work)
	if err != nil {
		t.Fatal(err)
	}
	w.State = domain.WorkAbandoned
	if err := store.SaveWork(dir, w); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, dir)
}

// F-0806 crit. 10: what the backend refuses by rule is set aside with why, and
// the others go on; a file that does not open is set aside too.
func TestApplyQueueSetsARefusedRequestAside(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	if _, err := StartWork(repoDir, projDir, "Other", nil, "", false, nil, ""); err != nil {
		t.Fatal(err)
	}
	mustEnqueueLog(t, repoDir, projDir, "before")
	closed, err := EnqueueWorkLog(repoDir, projDir, "W-0002", "", "to a closed work", logNow)
	if err != nil {
		t.Fatal(err)
	}
	mustEnqueueLog(t, repoDir, projDir, "after")
	closeWorkElsewhere(t, origin, "W-0002")
	apply(t, repoDir)
	for _, r := range mustReadQueue(t, repoDir) {
		if r.Code != closed || !strings.Contains(r.Aside, ErrLogWorkClosed.Error()) {
			t.Fatalf("left = %+v, want only %s set aside as closed", r, closed)
		}
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"before", "after"}) {
		t.Fatalf("log = %q, want the other two", texts)
	}
	bad := filepath.Join(queueDir(repoDir), "000000000000-q-bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustEnqueueLog(t, repoDir, projDir, "past the bad file")
	apply(t, repoDir)
	q := mustReadQueue(t, repoDir)
	if len(q) != 2 || q[0].Code != "q-bad" || q[0].Aside == "" || q[1].Code != closed {
		t.Fatalf("queue = %+v, want the unreadable and the refused set aside", q)
	}
}

// F-0806 crit. 10: a failure that is not the request's keeps it waiting.
func TestApplyQueueKeepsRequestOnAFailureFromOutside(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "kept")
	takeDown(t, origin)
	if err := applyAt(t, repoDir, logNow); err == nil {
		t.Fatal("applied with no origin")
	}
	if q := mustReadQueue(t, repoDir); len(q) != 1 || q[0].Aside != "" {
		t.Fatalf("queue = %+v, want it waiting", q)
	}
}

// F-0806 crit. 10, 11: a request born for another branch than the clone's will
// never apply: it is set aside with that reason and the others go on.
func TestApplyQueueSetsAsideARequestForAnotherBranch(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "stuck")
	mustEnqueueLog(t, repoDir, projDir, "behind it")
	r := mustReadQueue(t, repoDir)[0]
	r.Branch = "elsewhere" // the clone is on main, for good
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	apply(t, repoDir)
	q := mustReadQueue(t, repoDir)
	if len(q) != 1 || q[0].Code != r.Code || !strings.Contains(q[0].Aside, "backend branch elsewhere") {
		t.Fatalf("queue = %+v, want %s set aside for its branch", q, r.Code)
	}
	if strings.Contains(q[0].Aside, "delete") { // the clone is right: only the request is from before
		t.Fatalf("the reason sends the reader to the clone: %s", q[0].Aside)
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"behind it"}) {
		t.Fatalf("log = %q", texts)
	}
}

// declineBlocked makes origin decline a push whose content has "blocked".
func declineBlocked(t *testing.T, origin string) {
	t.Helper()
	hook := "#!/bin/sh\nwhile read -r old new ref; do\n" +
		"  if git grep -q blocked \"$new\" -- content; then echo 'push cannot contain secrets' >&2; exit 1; fi\ndone\n"
	if err := os.MkdirAll(filepath.Join(origin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
}

// F-0806 crit. 10: what the server declined stays in no clone. A request after
// another write's refusal is not refused for it, and a declined request does
// not read as written.
func TestADeclinedPushLeavesNothingInTheClone(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	declineBlocked(t, origin)
	if _, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "blocked on the spot", 0, logNow); err == nil {
		t.Fatal("the server took it")
	}
	mustEnqueueLog(t, repoDir, projDir, "fine")
	apply(t, repoDir)
	mustEnqueueLog(t, repoDir, projDir, "blocked in the queue")
	apply(t, repoDir)
	if q := mustReadQueue(t, repoDir); len(q) != 1 || q[0].Text != "blocked in the queue" || q[0].Aside == "" {
		t.Fatalf("queue = %+v, want only the declined one, set aside", q)
	}
	log, err := store.LoadLog(repoDir, "W-0001")
	if err != nil || len(log) != 1 || log[0].Text != "fine" {
		t.Fatalf("the clone holds %+v, %v, want only what the backend has", log, err)
	}
}

// F-0806 crit. 10: what the server refuses to receive (a hook, secret
// scanning) it refuses every time. The request is set aside with what the
// server said, and does not hold the ones behind it or a write on the spot.
func TestApplyQueueSetsAsideWhatTheServerDeclines(t *testing.T) {
	for name, sshDir := range map[string]string{"git": "", "go-git": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CERNE_SSH_DIR", sshDir)
			repoDir, projDir, origin := queueWork(t)
			declineBlocked(t, origin)
			code := mustEnqueueLog(t, repoDir, projDir, "blocked")
			mustEnqueueLog(t, repoDir, projDir, "fine")
			apply(t, repoDir)
			q := mustReadQueue(t, repoDir)
			if len(q) != 1 || q[0].Code != code || !strings.Contains(q[0].Aside, "push cannot contain secrets") {
				t.Fatalf("queue = %+v, want %s set aside with the server's words", q, code)
			}
			if strings.Contains(q[0].Aside, "\n") {
				t.Fatalf("the reason is not one line: %q", q[0].Aside)
			}
			if _, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "on the spot", 0, logNow); err != nil {
				t.Fatal(err)
			}
			if _, texts := originState(t, origin); !slices.Equal(texts, []string{"fine", "on the spot"}) {
				t.Fatalf("log = %q", texts)
			}
		})
	}
}

// F-0806 crit. 10: after a failure the queue's process tries at most once a
// minute.
func TestApplyQueueTriesOnceAMinute(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "later")
	up := takeDown(t, origin)
	if err := applyAt(t, repoDir, logNow); err == nil {
		t.Fatal("applied with no remote")
	}
	up()
	if err := applyAt(t, repoDir, logNow.Add(59*time.Second)); err != nil {
		t.Fatal(err)
	}
	if n := len(mustReadQueue(t, repoDir)); n != 1 {
		t.Fatalf("tried again within the minute: %d waiting", n)
	}
	if err := applyAt(t, repoDir, logNow.Add(61*time.Second)); err != nil {
		t.Fatal(err)
	}
	if n := len(mustReadQueue(t, repoDir)); n != 0 {
		t.Fatalf("%d waiting after the minute", n)
	}
}

// F-0806 crit. 10: a request set aside can be tried again or dropped.
func TestRetryAndDropASetAsideRequest(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "retried")
	r := mustReadQueue(t, repoDir)[0]
	if err := RetryQueued(repoDir, r.Code); !errors.Is(err, errNotSetAside) {
		t.Fatalf("retry of a waiting one = %v", err)
	}
	if err := DropQueued(repoDir, "q-none"); !errors.Is(err, errNoQueued) {
		t.Fatalf("drop of an unknown one = %v", err)
	}
	r.Aside = "why"
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	apply(t, repoDir)
	if _, texts := originState(t, origin); len(texts) != 0 {
		t.Fatalf("a set aside request was applied: %q", texts)
	}
	if err := RetryQueued(repoDir, r.Code); err != nil {
		t.Fatal(err)
	}
	apply(t, repoDir)
	if log, err := store.LoadLog(repoDir, "W-0001"); err != nil || len(log) != 1 {
		t.Fatalf("log = %v, %v", log, err)
	}
	bad := filepath.Join(queueDir(repoDir), "000000000009-q-bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RetryQueued(repoDir, "q-bad"); !errors.Is(err, errQueuedUnreadable) {
		t.Fatal("retried a file that does not open")
	}
	if err := DropQueued(repoDir, "q-bad"); err != nil {
		t.Fatal(err)
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v, want empty", q)
	}
}

// F-0806 crit. 10: what the filesystem refuses inside the mutation is not the
// request's fault: in doubt it keeps waiting.
func TestApplyQueueKeepsRequestOnAFilesystemError(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "kept")
	dir := filepath.Join(t.TempDir(), "breaker")
	if err := gitback.Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	// A file where the work's log folder goes: reading it fails.
	writeRepoFile(t, dir, "content/worklogs/W-0001", "not a folder")
	commitBackend(t, dir)
	if err := applyAt(t, repoDir, logNow); err == nil {
		t.Fatal("ApplyQueue succeeded over an unreadable log")
	}
	if q := mustReadQueue(t, repoDir); len(q) != 1 || q[0].Aside != "" {
		t.Fatalf("queue = %+v, want it waiting", q)
	}
}

// F-0806 crit. 7: a write on the spot that owns the queue lists again after it
// releases the lock: a request that arrived meanwhile does not wait.
func TestDrainTakesARequestAtTheLastInstant(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "first")
	arrived := false
	queueHookBeforeRemove = func() {
		if arrived {
			return
		}
		arrived = true
		mustEnqueueLog(t, repoDir, projDir, "late")
		apply(t, repoDir) // the late one's own process: the lock is taken
	}
	t.Cleanup(func() { queueHookBeforeRemove = nil })
	if _, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "spot", 0, logNow); err != nil {
		t.Fatal(err)
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"first", "late", "spot"}) || len(mustReadQueue(t, repoDir)) != 0 {
		t.Fatalf("log = %q, queue = %+v, want first, late, spot and nothing waiting", texts, mustReadQueue(t, repoDir))
	}
}

// F-0806 crit. 5, 8: import writes into the clone with no lock and commits all
// of it, so it holds the queue from before its first write: what waits is
// applied first, and the queue's process leaves the clone alone meanwhile.
func TestHoldQueueKeepsWhatImportWrites(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "before import")
	release, err := HoldQueue(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"before import"}) {
		t.Fatalf("log = %q, want the waiting request applied", texts)
	}
	imported := filepath.Join(repoDir, "imported.txt")
	if err := os.WriteFile(imported, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustEnqueueLog(t, repoDir, projDir, "during import")
	apply(t, repoDir) // its process finds the lock taken
	if _, err := os.Stat(imported); err != nil {
		t.Fatalf("the queue's process wiped import's file: %v", err)
	}
	if _, err := SyncCommitAndPush(repoDir, projDir, "cerne: import 1 document(s)"); err != nil {
		t.Fatal(err)
	}
	release()
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"before import", "during import"}) || len(mustReadQueue(t, repoDir)) != 0 {
		t.Fatalf("log = %q, want the late request applied on release", texts)
	}
}

// F-0806 crit. 10, 11: a request held by a failure that will not pass has a way
// out: the refusal of the held write names it, and it can be dropped while no
// one is applying it. The refusal does not advise the drop: the failure may be
// the network's, and then the request holds nothing.
func TestDropARequestThatHoldsTheQueue(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "stuck")
	mustEnqueueLog(t, repoDir, projDir, "behind it")
	r := mustReadQueue(t, repoDir)[0]
	up := takeDown(t, origin)
	_, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "spot", 0, logNow)
	for _, want := range []string{r.Code, "work log on W-0001", "'cerne queue'", "run the same command again"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to hold %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "drop") {
		t.Fatalf("err = %v, advises discarding", err)
	}
	lock, lerr := queueLock(repoDir, queueApplyLock)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if err := oslock.Lock(lock); err != nil {
		t.Fatal(err)
	}
	if err := DropQueued(repoDir, r.Code); !errors.Is(err, errQueueBusy) {
		t.Fatalf("drop while being applied = %v", err)
	}
	_ = lock.Close()
	if err := DropQueued(repoDir, r.Code); err != nil {
		t.Fatal(err)
	}
	// The drop answered without the network: what was behind is left, due now,
	// to the process the call opens.
	up()
	if _, texts := originState(t, origin); len(texts) != 0 || len(mustReadQueue(t, repoDir)) != 1 || !QueueDue(repoDir, time.Now()) {
		t.Fatalf("log = %q, queue = %+v", texts, mustReadQueue(t, repoDir))
	}
}

// F-0806 crit. 11: a request its owner wrote just before the drop got the lock
// is not answered as dropped.
func TestDropOfARequestJustWrittenSaysSo(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "written meanwhile")
	queueHookBeforeDrop = func() {
		queueHookBeforeDrop = nil
		if err := applyAt(t, repoDir, logNow); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { queueHookBeforeDrop = nil })
	if err := DropQueued(repoDir, code); !errors.Is(err, errNoQueued) {
		t.Fatalf("drop = %v, want it gone", err)
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"written meanwhile"}) {
		t.Fatalf("log = %q", texts)
	}
}

// F-0806 crit. 11: a request whose push landed before the process died is not
// reported as discarded; it is taken out, with no network.
func TestDropOfAnEntryAlreadyInTheBackend(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "landed")
	r := mustReadQueue(t, repoDir)[0]
	apply(t, repoDir)
	if err := saveRequest(r); err != nil { // the removal that never happened
		t.Fatal(err)
	}
	takeDown(t, origin)
	if err := DropQueued(repoDir, code); !errors.Is(err, ErrAlreadyWritten) {
		t.Fatalf("err = %v", err)
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v", q)
	}
}
