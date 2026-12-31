package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// F-0806 crit. 13: with no process and no network the request is stored: the
// answer says so, with its code and not to send it again, and succeeds as a
// queued one does.
func TestWorkLogWithNoProcessAndNoNetwork(t *testing.T) {
	projDir, origin, repoDir := queueProject(t)
	holdQueueProcess(t, errors.New("no fork"))
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "work", "log", "W-0001", "once", "--dir", projDir)
	q := waitingIn(t, repoDir)
	if err != nil || len(q) != 1 || !strings.Contains(out, "queued "+q[0].Code+": work log on W-0001") ||
		!strings.Contains(out, "do not send it again") || strings.Contains(out, "before this write") {
		t.Fatalf("out = %q, err = %v, queue = %+v", out, err, q)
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

// F-0806 crit. 10, 14: the process is this command, detached and marked as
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

// F-0806 crit. 10: any call that finds a request waiting opens the process,
// unless a try failed within the last minute; the process itself opens none.
func TestNextCallOpensTheQueue(t *testing.T) {
	projDir, origin, repoDir := queueProject(t)
	calls := holdQueueProcess(t, nil)
	run := func(args ...string) (opened int, out string) {
		t.Helper()
		before := *calls
		root := Root()
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(&buf)
		_ = Execute(root, append(args, "--dir", projDir))
		return *calls - before, buf.String()
	}
	if n, _ := run("work", "current"); n != 0 {
		t.Fatalf("opened %d with an empty queue", n)
	}
	if n, _ := run("work", "log", "W-0001", "x"); n != 1 {
		t.Fatalf("the write itself opened %d, want one", n)
	}
	if n, _ := run("work", "current"); n != 1 {
		t.Fatalf("the next call opened %d", n)
	}
	if n, out := run("hook", "session-rules"); n != 1 || strings.Contains(out, "queue") {
		t.Fatalf("a hook opened %d and printed %q", n, out)
	}
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	if n, _ := run("queue", "apply"); n != 0 {
		t.Fatalf("the queue's process opened %d", n)
	}
	// that try failed, so the next call waits a minute
	if n, _ := run("work", "current"); n != 0 || len(waitingIn(t, repoDir)) != 1 {
		t.Fatalf("opened %d right after a failed try", n)
	}
}

// F-0806 crit. 11: the list shows what waits and what was set aside, with each
// text; retry and drop resolve a request.
func TestQueueListRetryDrop(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(append([]string{"queue"}, args...), "--dir", projDir)...)
		if err != nil {
			t.Fatal(err, out)
		}
		return out
	}
	if out := run(); !strings.Contains(out, "nothing waits") {
		t.Fatalf("empty = %q", out)
	}
	mustCerne(t, "work", "log", "W-0001", "first text", "--dir", projDir)
	mustCerne(t, "work", "start", "another", "--dir", projDir) // a write on the spot takes it first
	mustCerne(t, "work", "log", "W-0001", "second text", "--dir", projDir)
	mustCerne(t, "work", "log", "W-0002", "third text", "--dir", projDir)
	q := waitingIn(t, repoDir)
	if len(q) != 2 {
		t.Fatalf("queue = %+v", q)
	}
	out := run()
	for _, want := range []string{q[0].Code, "waiting since ", "work log on W-0001", "second text", q[1].Code, "third text"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	if out := run("drop", q[0].Code); !strings.Contains(out, "dropped "+q[0].Code) {
		t.Fatalf("drop = %q", out)
	}
	// The drop writes nothing itself; the call opens the process for the rest.
	if left := waitingIn(t, repoDir); len(left) != 1 || entries(t, repoDir) != 1 {
		t.Fatalf("left = %+v, entries = %d", left, entries(t, repoDir))
	}
	if err := app.ApplyQueue(repoDir, time.Now()); err != nil {
		t.Fatal(err)
	}

	mustCerne(t, "work", "log", "W-0001", "for a closed work", "--dir", projDir)
	code := waitingIn(t, repoDir)[0].Code
	mustCerne(t, "work", "done", "W-0001", "--dir", projDir) // the drain applies it first
	mustCerne(t, "work", "log", "W-0002", "x", "--dir", projDir)
	code = waitingIn(t, repoDir)[0].Code
	setAsideForTest(t, repoDir, code, "the backend said no")
	if out := run(); !strings.Contains(out, code+"  set aside") || !strings.Contains(out, "the backend said no") {
		t.Fatalf("list = %q", out)
	}
	if out := run("retry", code); !strings.Contains(out, "written: work log on W-0002 ("+code+")") || len(waitingIn(t, repoDir)) != 0 {
		t.Fatalf("retry = %q, queue = %+v", out, waitingIn(t, repoDir))
	}
	if out, err := execCerne(t, "queue", "retry", "q-nothing", "--dir", projDir); err == nil {
		t.Fatalf("retry of an unknown code: %q", out)
	}
}

// setAsideForTest marks the stored request code as refused for why.
func setAsideForTest(t *testing.T, repoDir, code, why string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(repoDir), "queue", "*"+code+".json"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	data = append(bytes.TrimSuffix(bytes.TrimSpace(data), []byte("}")), []byte(`,"aside":"`+why+`"}`)...)
	if err := os.WriteFile(files[0], data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// F-0806 crit. 10: 'cerne next' lists what was set aside and what waits for
// more than ten minutes, each with the command that resolves it, until then.
func TestNextListsHeldWrites(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	got := heldWrites([]app.QueuedRequest{
		{Code: "q-fresh", At: now.Add(-9 * time.Minute)},
		{Code: "q-old", At: now.Add(-11 * time.Minute)},
		{Code: "q-aside", At: now, Aside: "no"},
	}, now)
	if len(got) != 2 || got[0].Code != "q-old" || got[1].Code != "q-aside" {
		t.Fatalf("held = %+v", got)
	}

	projDir, _, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "x", "--dir", projDir)
	code := waitingIn(t, repoDir)[0].Code
	if out := mustCerne(t, "next", "--dir", projDir); strings.Contains(out, code) {
		t.Fatalf("a fresh request is listed:\n%s", out)
	}
	setAsideForTest(t, repoDir, code, "the backend said no")
	out := mustCerne(t, "next", "--dir", projDir)
	for _, want := range []string{"WRITE QUEUE (1)", code + "  set aside, work log on W-0001: the backend said no", "cerne queue retry " + code, "cerne queue drop " + code} {
		if !strings.Contains(out, want) {
			t.Errorf("next lacks %q:\n%s", want, out)
		}
	}
	if out := mustCerne(t, "next", "--json", "--dir", projDir); !strings.Contains(out, `"write_queue"`) {
		t.Errorf("json lacks the queue:\n%s", out)
	}
	mustCerne(t, "queue", "drop", code, "--dir", projDir)
	if out := mustCerne(t, "next", "--dir", projDir); strings.Contains(out, "WRITE QUEUE") {
		t.Errorf("still listed after the drop:\n%s", out)
	}
}

// F-0806 crit. 11: a request that only waits, the network being down, is never
// advised to be discarded.
func TestNextDoesNotAdviseDroppingAWaitingWrite(t *testing.T) {
	out := &bytes.Buffer{}
	printHeldWrites(out, []app.QueuedRequest{{Code: "q-old", What: "work log on W-0001", Kind: "worklog", At: time.Now().Add(-time.Hour)}})
	if !strings.Contains(out.String(), "q-old") || strings.Contains(out.String(), "drop") {
		t.Fatalf("out = %q", out)
	}
}

// F-0806 crit. 11: a request that cannot be read offers only the drop, which
// is all that can be done with it.
func TestNextOffersOnlyTheDropForAnUnreadableRequest(t *testing.T) {
	out := &bytes.Buffer{}
	printHeldWrites(out, []app.QueuedRequest{{Code: "q-bad", What: "unknown request", Aside: "unreadable: bad file"}})
	if !strings.Contains(out.String(), "cerne queue drop q-bad") || strings.Contains(out.String(), "retry") {
		t.Fatalf("out = %q", out)
	}
}

// F-0806 crit. 10: a process that cannot even open the project marks the failed
// try, so the next calls do not open another one for a minute.
func TestQueueProcessThatCannotOpenTheProjectWaitsAMinute(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "x", "--dir", projDir)
	if err := os.RemoveAll(repoDir); err != nil { // the clone is gone, and no network
		t.Fatal(err)
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(cfg.Backend, cfg.Backend+".down"); err != nil {
		t.Fatal(err)
	}
	if out := mustCerne(t, "queue", "apply", "--dir", projDir); out == "" {
		t.Fatal("the process opened the project")
	}
	if app.QueueDue(repoDir, time.Now()) {
		t.Fatal("due again at once")
	}
}

// F-0806 crit. 1: note feedback answers once its request is stored, with the
// base out of reach.
func TestNoteFeedbackIsQueued(t *testing.T) {
	projDir, origin, repoDir := setupProject(t)
	seedResultFeatures(t, repoDir, domain.StateImplemented)
	seedLearnNote(t, repoDir, "N-0001", "body", nil, nil, domain.NoteActive, time.Now())
	commitBackend(t, repoDir)
	shownOn(t, repoDir, "s1", "F-0001", "N-0001")
	holdQueueProcess(t, nil)
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "note", "feedback", "F-0001", "--helped", "N-0001", "--dir", projDir)
	q := waitingIn(t, repoDir)
	if err != nil || len(q) != 1 || !strings.Contains(out, "queued "+q[0].Code+": note feedback on F-0001") {
		t.Fatalf("out = %q, err = %v, queue = %+v", out, err, q)
	}
}

// F-0806 crit. 12: show marks a waiting entry as queued, and the end of the
// turn does not ask for what waits; a set aside one is asked again.
func TestQueuedEntryCountsAsWritten(t *testing.T) {
	projDir, repoDir := findingsProject(t, "sess-queued")
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "found the leak", "--dir", projDir)
	code := waitingIn(t, repoDir)[0].Code
	if out := mustCerne(t, "show", "W-0001", "--dir", projDir); !strings.Contains(out, "queued "+code) || !strings.Contains(out, "found the leak") {
		t.Fatalf("show lacks the queued entry:\n%s", out)
	}
	stop := func() string {
		t.Helper()
		tr := stopTranscript(t, toolCalls(minFindingCalls), nil)
		out, err := execCerneStdin(t, stopWithTranscript(t, "sess-queued", projDir, tr), "hook", "stop-check")
		if err != nil {
			t.Fatal(err, out)
		}
		return out
	}
	if out := stop(); strings.Contains(out, "work log") {
		t.Fatalf("asked for what waits:\n%s", out)
	}
	setAsideForTest(t, repoDir, code, "no")
	if out := stop(); !strings.Contains(out, "work log") {
		t.Fatalf("a set aside entry counted:\n%s", out)
	}
}

// F-0806 crit. 6: the second skip is refused at once, with the code that waits.
func TestSecondLearningsSkipIsRefused(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	seedResultFeatures(t, repoDir, domain.StateImplemented)
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", learnBody))
	commitBackend(t, repoDir)
	holdQueueProcess(t, nil)
	mustCerne(t, "feature", "learnings", "--skip", "F-0001", "--reason", "one", "--dir", projDir)
	code := waitingIn(t, repoDir)[0].Code
	_, err := execCerne(t, "feature", "learnings", "--skip", "F-0001", "--reason", "two", "--dir", projDir)
	if !errors.Is(err, app.ErrAlreadyTriaged) || !strings.Contains(err.Error(), code) || len(waitingIn(t, repoDir)) != 1 {
		t.Fatalf("err = %v, queue = %+v", err, waitingIn(t, repoDir))
	}
}

// F-0806 crit. 14: 'stats --calls' says how long requests waited in the queue,
// how many were tried more than once and how many were set aside, also with no
// agent call in the period.
func TestStatsCallsShowsTheQueue(t *testing.T) {
	out := &bytes.Buffer{}
	renderCallStats(out, app.CallTimes{Queue: &app.QueueTimes{Written: 12, Median: 1200, P90: 4000, Retried: 2, SetAside: 1}})
	want := "Write queue: 12 requests written, waited median 1.2s, p90 4.0s; 2 tried more than once; 1 set aside"
	if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "No agent calls logged") {
		t.Fatalf("out = %q", out)
	}
	out.Reset()
	renderCallStats(out, app.CallTimes{Queue: &app.QueueTimes{Written: 1}})
	if !strings.Contains(out.String(), "Write queue: 1 request written,") {
		t.Fatalf("one request: %q", out)
	}
	out.Reset()
	renderCallStats(out, app.CallTimes{})
	if strings.Contains(out.String(), "Write queue") {
		t.Fatalf("a queue with nothing: %q", out)
	}
}

// F-0806 crit. 11: why a waiting request is stuck shows in 'queue' and 'next',
// with how many times it was tried.
func TestAStuckWriteSaysWhy(t *testing.T) {
	projDir, origin, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "x", "--dir", projDir)
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	if err := app.ApplyQueue(repoDir, time.Now()); err == nil {
		t.Fatal("applied with no origin")
	}
	q := waitingIn(t, repoDir)
	if len(q) != 1 || q[0].Tries != 1 || !strings.Contains(q[0].LastError, "git fetch") {
		t.Fatalf("queue = %+v", q)
	}
	listed := mustCerne(t, "queue", "--dir", projDir)
	held := &bytes.Buffer{}
	q[0].At = time.Now().Add(-time.Hour)
	printHeldWrites(held, q)
	for name, out := range map[string]string{"queue": listed, "next": held.String()} {
		if !strings.Contains(out, "last try failed (1 try): ") || !strings.Contains(out, "git fetch") {
			t.Errorf("%s = %q", name, out)
		}
	}
}

// F-0806 crit. 11: the drop of an entry the backend already has says so.
func TestDropSaysTheEntryWasAlreadyWritten(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "landed", "--dir", projDir)
	code := waitingIn(t, repoDir)[0].Code
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(repoDir), "queue", "*.json"))
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := app.ApplyQueue(repoDir, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files[0], body, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "queue", "drop", code, "--dir", projDir)
	if err != nil || !strings.Contains(out, code+" had already been written") || strings.Contains(out, "dropped") {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}

// F-0806 crit. 1: offline with something queued, what the local copy refuses is
// refused with its reason, saying that only the local copy was asked, and why.
func TestARefusalComesOutWhileTheQueueWaits(t *testing.T) {
	projDir, origin, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "waits", "--dir", projDir)
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want error
	}{
		{[]string{"work", "log", "W-9999", "x"}, app.ErrLogWorkNotFound},
		{[]string{"feature", "learnings", "--skip", "F-0099", "--reason", "r"}, app.ErrNoSuchFeature},
		{[]string{"note", "feedback", "F-0099", "--helped", "N-0001"}, app.ErrNoSuchFeature},
	} {
		_, err := execCerne(t, append(c.args, "--dir", projDir)...)
		if !errors.Is(err, c.want) || !errors.Is(err, app.ErrQueueWaiting) {
			t.Errorf("%v: err = %v", c.args, err)
			continue
		}
		msg := err.Error()
		local := strings.Index(msg, "checked only on the local copy")
		if !strings.HasPrefix(msg, c.want.Error()) || local < 0 || !strings.Contains(msg[local:], "git fetch") {
			t.Errorf("%v: err = %v", c.args, err)
		}
	}
	// What the copy accepts still says why it cannot be written now.
	_, err := execCerne(t, "work", "log", "W-0001", "x", "--wait", "--dir", projDir)
	if !errors.Is(err, app.ErrQueueWaiting) || len(waitingIn(t, repoDir)) != 1 {
		t.Fatalf("err = %v", err)
	}
}

// F-0806 crit. 6, 13: the same write repeated with --wait while the first still
// waits writes that one, not a second; with no network it fails as --wait does
// and stores nothing more.
func TestARepeatWithWaitAppliesTheWaitingRequest(t *testing.T) {
	projDir, origin, repoDir := queueProject(t)
	holdQueueProcess(t, nil)
	t.Setenv("CERNE_SESSION", "11111111-aaaa")
	mustCerne(t, "work", "log", "W-0001", "once", "--dir", projDir)
	code := waitingIn(t, repoDir)[0].Code
	if err := os.Rename(origin, origin+".down"); err != nil {
		t.Fatal(err)
	}
	_, err := execCerne(t, "work", "log", "W-0001", "once", "--wait", "--dir", projDir)
	if !errors.Is(err, app.ErrQueueWaiting) || len(waitingIn(t, repoDir)) != 1 {
		t.Fatalf("offline: err = %v, queue = %+v", err, waitingIn(t, repoDir))
	}
	if err := os.Rename(origin+".down", origin); err != nil {
		t.Fatal(err)
	}
	out := mustCerne(t, "work", "log", "W-0001", "once", "--wait", "--dir", projDir)
	if !strings.HasPrefix(out, "written: work log on W-0001 ("+code+")\n") || entries(t, repoDir) != 1 || len(waitingIn(t, repoDir)) != 0 {
		t.Fatalf("out = %q, entries = %d, queue = %+v", out, entries(t, repoDir), waitingIn(t, repoDir))
	}
	// with nothing waiting, --wait is what it was
	if out := mustCerne(t, "work", "log", "W-0001", "once", "--wait", "--dir", projDir); !strings.HasPrefix(out, "logged #2") {
		t.Fatalf("out = %q", out)
	}
}

// F-0806 crit. 6, 13: the same for a skip under CI.
func TestARepeatedSkipUnderCIAppliesTheWaitingRequest(t *testing.T) {
	projDir, _, repoDir := queueProject(t)
	seedResultFeatures(t, repoDir, domain.StateImplemented)
	result := filepath.Join(repoDir, "content", "features", "F-0001", "result.md")
	if err := os.WriteFile(result, []byte("# Card\n\n## Learnings and deviations\n\n- one file per request\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	holdQueueProcess(t, nil)
	t.Setenv("CERNE_SESSION", "11111111-aaaa")
	skip := []string{"feature", "learnings", "--skip", "F-0001", "--reason", "r", "--dir", projDir}
	mustCerne(t, skip...)
	t.Setenv("CI", "true")
	if out := mustCerne(t, skip...); !strings.HasPrefix(out, "written: learnings skip of F-0001") || len(waitingIn(t, repoDir)) != 0 {
		t.Fatalf("out = %q, queue = %+v", out, waitingIn(t, repoDir))
	}
}
