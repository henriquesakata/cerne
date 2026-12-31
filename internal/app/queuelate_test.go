package app

import (
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// landLate dies between the commit and the push, then applies again with that
// first push landing after the second try's search for the code and before its
// own push: a push cut at the time limit, or a git that outlived cerne.
func landLate(t *testing.T, repoDir string) {
	t.Helper()
	die(t, repoDir, "between commit and push")
	first, err := gitback.HeadSHA(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		if out, err := exec.Command("git", "-C", repoDir, "push", "-q", "origin", first+":refs/heads/main").CombinedOutput(); err != nil {
			t.Errorf("late push: %v\n%s", err, out)
		}
	}
	t.Cleanup(func() { reconcileHookBeforePush = nil })
	if err := applyAt(t, repoDir, logNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// F-0806 crit. 4, 5: a push that lands late is not written a second time, and
// the request is not set aside for finding itself done.
func TestAPushThatLandsLateIsWrittenOnce(t *testing.T) {
	cases := map[string]struct {
		enqueue func(t *testing.T, repoDir, projDir string)
		event   string
	}{
		"log": {event: "", enqueue: func(t *testing.T, repoDir, projDir string) { mustEnqueueLog(t, repoDir, projDir, "once") }},
		"skip": {event: eventLearningsTriaged, enqueue: func(t *testing.T, repoDir, projDir string) {
			card := cardFixture(t, repoDir)
			if _, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "r", nil, logNow); err != nil {
				t.Fatal(err)
			}
		}},
		"feedback": {event: eventNoteFeedback, enqueue: func(t *testing.T, repoDir, projDir string) {
			card := cardFixture(t, repoDir)
			args := queuedArgs{Kind: queuedFeedback, Card: card, Helped: []string{"N-0001"}}
			if _, err := enqueue(repoDir, projDir, queued{queuedArgs: args}, logNow); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, origin := queueWork(t)
			c.enqueue(t, repoDir, projDir)
			landLate(t, repoDir)
			events, texts := originState(t, origin)
			if c.event == "" {
				if !slices.Equal(texts, []string{"once"}) {
					t.Fatalf("log = %q", texts)
				}
			} else if n := len(events) - len(slices.DeleteFunc(slices.Clone(events), func(e string) bool { return e == c.event })); n != 1 {
				t.Fatalf("%d %s events, want 1: %v", n, c.event, events)
			}
			if q := mustReadQueue(t, repoDir); len(q) != 0 {
				t.Fatalf("queue = %+v", q)
			}
		})
	}
}

// F-0806 crit. 4: a second try that loses the race to a commit of the same
// request whose file differs (another cerne wrote it) ends as written, instead
// of taking the next number.
func TestAPushThatLandsLateIsSeenByTheNextRound(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "once")
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveLogEntry(other, "W-0001", store.LogEntry{Seq: 1, Text: "once", Actor: "written before"}); err != nil {
		t.Fatal(err)
	}
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		changes, err := gitback.WorktreeChanges(other)
		if err != nil {
			t.Error(err)
		}
		if _, err := gitback.CommitPaths(other, []string{changes[0].Path}, "cerne: log #1 on W-0001\n\n"+requestMark+code); err != nil {
			t.Error(err)
		}
		if err := gitback.Push(other); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { reconcileHookBeforePush = nil })
	if err := applyAt(t, repoDir, logNow); err != nil {
		t.Fatal(err)
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"once"}) {
		t.Fatalf("log = %q", texts)
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v", q)
	}
}

// F-0806 crit. 6: a repeat is found before the rules are asked, on a clone that
// may already hold what the first one wrote.
func TestARepeatedSkipAlreadyCommittedGetsTheFirstCode(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	card := cardFixture(t, repoDir)
	skip := func() (string, error) {
		return EnqueueLearningsSkip(repoDir, projDir, []string{card}, "r", nil, logNow)
	}
	first, err := skip()
	if err != nil {
		t.Fatal(err)
	}
	die(t, repoDir, "before the removal")
	if again, err := skip(); err != nil || again != first {
		t.Fatalf("repeat = %s, %v; want %s", again, err, first)
	}
}
