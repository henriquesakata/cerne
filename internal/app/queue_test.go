package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// queueWork is logWork with a known agent session.
func queueWork(t *testing.T) (repoDir, projDir, origin string) {
	t.Helper()
	repoDir, projDir, origin = logWork(t)
	t.Setenv("CERNE_SESSION", "11111111-aaaa")
	return
}

func mustEnqueueLog(t *testing.T, repoDir, projDir, text string) string {
	t.Helper()
	code, err := EnqueueWorkLog(repoDir, projDir, "W-0001", "", text, logNow)
	if err != nil {
		t.Fatalf("EnqueueWorkLog(%q): %v", text, err)
	}
	return code
}

func mustReadQueue(t *testing.T, repoDir string) []queued {
	t.Helper()
	q, err := readQueue(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// F-0806 crit. 3: a request is one whole file, readable by its owner only, and
// an unfinished write is not a request. Nothing is written to the backend.
func TestEnqueueStoresOneWholeFile(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	before, _ := gitback.HeadSHA(repoDir)
	code := mustEnqueueLog(t, repoDir, projDir, "first")
	second := mustEnqueueLog(t, repoDir, projDir, "second")
	if err := os.WriteFile(filepath.Join(queueDir(repoDir), ".tmp-half"), []byte(`{"co`), 0o600); err != nil {
		t.Fatal(err)
	}
	q := mustReadQueue(t, repoDir)
	if len(q) != 2 || q[0].Code != code || q[1].Code != second || q[0].Text != "first" {
		t.Fatalf("queue = %+v, want %s then %s", q, code, second)
	}
	r := q[0]
	tip, _ := gitback.TrackingHeadSHA(repoDir)
	if r.By != "human" || r.Actor != "human" || r.Session != "11111111-aaaa" || r.Branch != "main" || r.Birth != tip || !r.At.Equal(logNow) {
		t.Fatalf("request = %+v: fields not resolved", r)
	}
	if runtime.GOOS != "windows" {
		entries, _ := os.ReadDir(queueDir(repoDir))
		for _, e := range entries {
			info, _ := e.Info()
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("%s has mode %v, want 0600", e.Name(), info.Mode().Perm())
			}
		}
	}
	if after, _ := gitback.HeadSHA(repoDir); after != before {
		t.Fatal("enqueuing committed")
	}
	if _, texts := originState(t, origin); len(texts) != 0 {
		t.Fatalf("enqueuing sent %v", texts)
	}
}

// F-0806 crit. 6: an equal request of the same session returns the first code.
func TestEnqueueRepeatReturnsFirstCode(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	code := mustEnqueueLog(t, repoDir, projDir, "same")
	if again := mustEnqueueLog(t, repoDir, projDir, "same"); again != code {
		t.Fatalf("repeat = %s, want %s", again, code)
	}
	if other := mustEnqueueLog(t, repoDir, projDir, "different"); other == code {
		t.Fatal("a different request got the same code")
	}
	t.Setenv("CERNE_SESSION", "22222222-bbbb")
	if other := mustEnqueueLog(t, repoDir, projDir, "same"); other == code {
		t.Fatal("another session got the first session's code")
	}
	t.Setenv("CERNE_SESSION", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	a, b := mustEnqueueLog(t, repoDir, projDir, "unknown"), mustEnqueueLog(t, repoDir, projDir, "unknown")
	if a == b {
		t.Fatal("with no known session each request is one")
	}
	if n := len(mustReadQueue(t, repoDir)); n != 5 {
		t.Fatalf("%d requests, want 5", n)
	}
}

// F-0806 crit. 2: what the local copy refuses is not stored.
func TestEnqueueRefusesWhatTheCopyRefuses(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	for name, c := range map[string]struct {
		run  func() error
		want error
	}{
		"no work": {func() error { _, err := EnqueueWorkLog(repoDir, projDir, "W-0009", "", "x", logNow); return err }, ErrLogWorkNotFound},
		"empty":   {func() error { _, err := EnqueueWorkLog(repoDir, projDir, "W-0001", "", " ", logNow); return err }, ErrLogEmpty},
		"e-mail":  {func() error { _, err := EnqueueWorkLog(repoDir, projDir, "W-0001", "", "a@b.com", logNow); return err }, ErrLogPersonal},
		"no card": {func() error {
			_, err := EnqueueLearningsSkip(repoDir, projDir, []string{"F-0099"}, "r", nil, logNow)
			return err
		}, ErrNoSuchFeature},
		"no note": {func() error {
			_, err := EnqueueNoteFeedback(repoDir, projDir, filepath.Dir(repoDir), "F-0099", []string{"N-0001"}, nil, "", logNow)
			return err
		}, ErrNoSuchFeature},
	} {
		if err := c.run(); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v, want empty", q)
	}
}

// F-0806 crit. 2, 9: a project that names another backend branch than the
// clone's is refused at birth, as a write on the spot is: queued, it would
// never apply and would hold every write of the other worktrees.
func TestEnqueueRefusesAnotherBackendBranch(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	cfg := project.Config{ProjectID: "demo", Backend: origin, Git: project.GitConfig{BackendBranch: "elsewhere"}}
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := EnqueueWorkLog(repoDir, projDir, "W-0001", "", "x", logNow); !errors.Is(err, gitback.ErrBranchMismatch) {
		t.Fatalf("err = %v, want the branch mismatch", err)
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v, want empty", q)
	}
}

// F-0806 crit. 6, 10: a second triage of a card that already waits is refused at
// birth, not set aside later; the same request repeated is still the first.
func TestEnqueueRefusesASecondSkipOfACardThatWaits(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	card := cardFixture(t, repoDir)
	first, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "one reason", nil, logNow)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "one reason", nil, logNow)
	if err != nil || again != first {
		t.Fatalf("repeat = %q, %v, want %q", again, err, first)
	}
	_, err = EnqueueLearningsSkip(repoDir, projDir, []string{card}, "another reason", nil, logNow)
	if !errors.Is(err, ErrSkipQueued) || !errors.Is(err, ErrAlreadyTriaged) || !strings.Contains(err.Error(), first) {
		t.Fatalf("second = %v", err)
	}
	if n := len(mustReadQueue(t, repoDir)); n != 1 {
		t.Fatalf("queue holds %d", n)
	}
}

// F-0806 crit. 6: an answer given again after another one about the same card is
// not a repeat, else the card would end with the one in the middle. An equal
// log entry still waiting is the same entry, whatever came between.
func TestEnqueueARepeatAfterAnotherAnswerIsANewRequest(t *testing.T) {
	repoDir, projDir, _ := queueWork(t)
	answer := func(card string, helped ...string) string {
		t.Helper()
		code, err := enqueue(repoDir, projDir, queued{queuedArgs: queuedArgs{Kind: queuedFeedback, Card: card, Helped: helped}}, logNow)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	x := answer("F-0001", "N-0001")
	answer("F-0002", "N-0002")
	if again := answer("F-0001", "N-0001"); again != x {
		t.Fatalf("an answer about another card broke the repeat: %s, %s", again, x)
	}
	y := answer("F-0001", "N-0002")
	back := answer("F-0001", "N-0001")
	if back == x || back == y {
		t.Fatalf("X after Y returned %s (X %s, Y %s)", back, x, y)
	}
	if again := answer("F-0001", "N-0001"); again != back {
		t.Fatalf("repeat of the last answer = %s, want %s", again, back)
	}
	// another session's answer about the card stands between too
	t.Setenv("CERNE_SESSION", "22222222-bbbb")
	answer("F-0001", "N-0003")
	t.Setenv("CERNE_SESSION", "11111111-aaaa")
	if again := answer("F-0001", "N-0001"); again == back {
		t.Fatalf("X after another session's Y returned %s", again)
	}
	first := mustEnqueueLog(t, repoDir, projDir, "a")
	mustEnqueueLog(t, repoDir, projDir, "b")
	if again := mustEnqueueLog(t, repoDir, projDir, "a"); again != first {
		t.Fatalf("log entry = %s, want the first %s", again, first)
	}
}
