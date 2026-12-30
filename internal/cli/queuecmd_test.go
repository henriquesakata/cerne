package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// holdQueueProcess keeps the queue's process from applying anything, so the
// request stays where the command left it; it returns how often it was asked.
func holdQueueProcess(t *testing.T, err error) *int {
	t.Helper()
	calls, old := 0, startQueue
	t.Cleanup(func() { startQueue = old })
	startQueue = func(_, _ string) error { calls++; return err }
	return &calls
}

func queueProject(t *testing.T) (projDir, origin, repoDir string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	mustCerne(t, "work", "start", "investigate the queue", "--dir", projDir)
	return projDir, origin, repoDir
}

func waitingIn(t *testing.T, repoDir string) []app.QueuedRequest {
	t.Helper()
	q, err := app.QueuedRequests(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func entries(t *testing.T, repoDir string) int {
	t.Helper()
	log, err := store.LoadLog(repoDir, "W-0001")
	if err != nil {
		t.Fatal(err)
	}
	return len(log)
}

// F-0806 crit. 1: the answer comes with the base out of reach, says the code
// and that it is queued, and gives no entry number.
func TestWorkLogIsQueued(t *testing.T) {
	projDir, origin, repoDir := queueProject(t)
	calls := holdQueueProcess(t, nil)
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "work", "log", "W-0001", "queued text", "--dir", projDir)
	if err != nil {
		t.Fatal(err, out)
	}
	q := waitingIn(t, repoDir)
	if len(q) != 1 || !strings.Contains(out, "queued "+q[0].Code+": work log on W-0001") || strings.Contains(out, "#") {
		t.Fatalf("out = %q, queue = %+v", out, q)
	}
	if *calls != 1 || entries(t, repoDir) != 0 {
		t.Fatalf("calls = %d, entries = %d", *calls, entries(t, repoDir))
	}
}

// F-0806 crit. 13: on the spot with --wait, under CI, with a queue that cannot
// be written and for a correction.
func TestWorkLogOnTheSpot(t *testing.T) {
	cases := map[string]func(t *testing.T, repoDir string) []string{
		"wait": func(*testing.T, string) []string { return []string{"--wait"} },
		"CI": func(t *testing.T, _ string) []string {
			t.Setenv("CI", "true")
			return nil
		},
		"unwritable queue": func(t *testing.T, repoDir string) []string {
			if err := os.WriteFile(filepath.Join(filepath.Dir(repoDir), "queue"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return nil
		},
		"correction": func(t *testing.T, repoDir string) []string { return []string{"--corrects", "1"} },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := queueProject(t)
			calls := holdQueueProcess(t, nil)
			want := 1
			args := setup(t, repoDir)
			if name == "correction" {
				mustCerne(t, "work", "log", "W-0001", "first", "--wait", "--dir", projDir)
				want = 2
			}
			out, err := execCerne(t, append([]string{"work", "log", "W-0001", "x", "--dir", projDir}, args...)...)
			if err != nil || !strings.Contains(out, "logged #") || entries(t, repoDir) != want || *calls != 0 {
				t.Fatalf("out = %q, err = %v, calls = %d", out, err, *calls)
			}
		})
	}
}

// F-0806 crit. 13: a process that does not start leaves the stored request,
// which is applied once, not written again.
func TestWorkLogWhenTheProcessDoesNotStart(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	holdQueueProcess(t, errors.New("no fork"))
	out, err := execCerne(t, "work", "log", "W-0001", "once", "--dir", projDir)
	if err != nil || !strings.Contains(out, "written: work log on W-0001") {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	if entries(t, repoDir) != 1 || len(waitingIn(t, repoDir)) != 0 {
		t.Fatalf("entries = %d, queue = %+v", entries(t, repoDir), waitingIn(t, repoDir))
	}
}

// F-0806 crit. 1: a refusal is today's, at once, and nothing is stored.
func TestRefusedWorkLogIsNotQueued(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	calls := holdQueueProcess(t, nil)
	_, err := execCerne(t, "work", "log", "W-9999", "x", "--dir", projDir)
	if !errors.Is(err, app.ErrLogWorkNotFound) || len(waitingIn(t, repoDir)) != 0 || *calls != 0 {
		t.Fatalf("err = %v, queue = %+v", err, waitingIn(t, repoDir))
	}
}

// F-0806 crit. 1: the triage of the learnings is queued too.
func TestLearningsSkipIsQueued(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	seedResultFeatures(t, repoDir, domain.StateImplemented)
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", learnBody))
	commitBackend(t, repoDir)
	holdQueueProcess(t, nil)
	out, err := execCerne(t, "feature", "learnings", "--skip", "f-0001", "--reason", "none", "--dir", projDir)
	q := waitingIn(t, repoDir)
	if err != nil || len(q) != 1 || !strings.Contains(out, "queued "+q[0].Code+": learnings skip of F-0001") {
		t.Fatalf("out = %q, err = %v, queue = %+v", out, err, q)
	}
}

// F-0806 crit. 10: the process is this command, detached and marked as
// background, so the call log tells it from the agent's calls.
func TestQueueProcess(t *testing.T) {
	c := queueProcess("/bin/cerne", "/p", os.Stderr)
	if got := strings.Join(c.Args[1:], " "); got != "queue apply --dir /p" || c.Stdin != nil {
		t.Fatalf("args = %q, stdin = %v", got, c.Stdin)
	}
	if !slices.Contains(c.Env, project.BackgroundEnv+"=1") {
		t.Fatal("not marked as background")
	}
}
