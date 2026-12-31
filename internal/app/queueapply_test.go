package app

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// gitLog is git log of origin's main in the given format, newest first.
func gitLog(t *testing.T, origin, branch, format string) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", origin, "log", "--format="+format, branch).Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

func apply(t *testing.T, repoDir string) {
	t.Helper()
	if err := applyAt(t, repoDir, logNow); err != nil {
		t.Fatalf("ApplyQueue: %v", err)
	}
}

// cardFixture adds an implemented feature with a learnings item and a note to
// the backend, and returns the card's id.
func cardFixture(t *testing.T, repoDir string) string {
	t.Helper()
	f := store.Feature{ID: "F-0001", Title: "Card", State: domain.StateImplemented, CreatedAt: logNow}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, repoDir, "content/features/F-0001/result.md",
		"# Card\n\n## Learnings and deviations\n\n- the queue has one file per request\n")
	commitBackend(t, repoDir)
	return f.ID
}

// folderBytes is every file of the project folder with its bytes.
func folderBytes(t *testing.T, projDir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(projDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// F-0806 crit. 3, 4: each kind enters the backend in one commit that carries
// its code, and leaves the queue.
// F-0806 crit. 2: applying writes nothing to the project folder.
func TestApplyQueueOneCommitPerRequest(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	card := cardFixture(t, repoDir)
	work := mustEnqueueLog(t, repoDir, projDir, "queued entry")
	feedback, err := enqueue(repoDir, projDir, queued{
		queuedArgs: queuedArgs{Kind: queuedFeedback, Card: card, Helped: []string{"N-0001"}},
		Contexts:   map[string][]string{"N-0001": {"path:x.go"}},
	}, logNow)
	if err != nil {
		t.Fatal(err)
	}
	skip, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "nothing durable", nil, logNow)
	if err != nil {
		t.Fatal(err)
	}
	files := folderBytes(t, projDir)
	before := len(gitLog(t, origin, "main", "%H"))

	apply(t, repoDir)

	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v, want empty", q)
	}
	msgs := gitLog(t, origin, "main", "%B%x00")
	log := strings.Join(msgs, "\n")
	if got := len(gitLog(t, origin, "main", "%H")) - before; got != 3 {
		t.Fatalf("%d commits, want 3:\n%s", got, log)
	}
	subjects := gitLog(t, origin, "main", "%s|%(trailers:key=Cerne-Request,valueonly,separator=%x2C)")
	want := []string{
		"cerne: learnings of F-0001 triaged|" + skip,
		"cerne: note feedback on F-0001|" + feedback,
		"cerne: log #1 on W-0001|" + work,
	}
	if !slices.Equal(subjects[:3], want) {
		t.Fatalf("commits = %q, want %q", subjects[:3], want)
	}
	events, texts := originState(t, origin)
	if !slices.Equal(texts, []string{"queued entry"}) || !slices.Contains(events, eventNoteFeedback) || !slices.Contains(events, eventLearningsTriaged) {
		t.Fatalf("origin: events %v, log %q", events, texts)
	}
	if after := folderBytes(t, projDir); len(after) != len(files) {
		t.Fatalf("the project folder changed: %v -> %v", files, after)
	} else {
		for p, b := range files {
			if after[p] != b {
				t.Fatalf("%s changed", p)
			}
		}
	}
}

// F-0806 crit. 3: a commit or push that fails keeps the request.
func TestApplyQueueKeepsRequestWhenThePushFails(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "kept")
	reconcileHookBeforePush = func(int) {
		if err := os.Rename(origin, origin+".away"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { reconcileHookBeforePush = nil })
	if err := applyAt(t, repoDir, logNow); err == nil {
		t.Fatal("ApplyQueue reported success with no remote")
	}
	if q := mustReadQueue(t, repoDir); len(q) != 1 || q[0].Aside != "" {
		t.Fatalf("queue = %+v, want the request still waiting", q)
	}
}

// F-0806 crit. 4: a code already on the remote branch only leaves the queue.
func TestApplyQueueSkipsACodeAlreadyOnTheRemote(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	mustEnqueueLog(t, repoDir, projDir, "once")
	r := mustReadQueue(t, repoDir)[0]
	apply(t, repoDir)
	if err := saveRequest(r); err != nil {
		t.Fatal(err)
	}
	// The local copy goes back to before the commit: only the remote has it.
	if err := gitback.ResetHard(repoDir, r.Birth); err != nil {
		t.Fatal(err)
	}
	before := len(gitLog(t, origin, "main", "%H"))
	apply(t, repoDir)
	if got := len(gitLog(t, origin, "main", "%H")); got != before {
		t.Fatalf("%d new commits, want none", got-before)
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v, want empty", q)
	}
}

// F-0806 crit. 9: author, recorded_by, time, commit author and branch are the
// request's, though the worktree it came from is gone.
func TestApplyQueueCarriesTheRequestsFields(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	t.Setenv("CERNE_ACTOR", "agent")
	cfg := project.Config{ProjectID: "demo", Backend: origin, Git: project.GitConfig{BackendBranch: "docs", CommitAs: "user"}}
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"checkout", "-q", "-b", "docs"}, {"push", "-q", "-u", "origin", "docs"},
		{"config", "user.name", "Dev"}, {"config", "user.email", "dev@example.com"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repoDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	mustEnqueueLog(t, repoDir, projDir, "from a gone worktree")
	if err := os.RemoveAll(projDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_ACTOR", "someone-else")
	t.Setenv("CERNE_SESSION", "33333333-cccc")
	if err := applyAt(t, repoDir, logNow.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := gitLog(t, origin, "docs", "%an <%ae>")[0]; got != "Dev <dev@example.com>" {
		t.Fatalf("commit author = %q", got)
	}
	log, err := store.LoadLog(repoDir, "W-0001")
	if err != nil || len(log) != 1 {
		t.Fatalf("log = %+v, %v", log, err)
	}
	want := "agent:session-11111111"
	if e := log[0]; e.Actor != want || e.RecordedBy != want || e.UTC != "2026-11-13T15:33:00Z" {
		t.Fatalf("entry = %+v", e)
	}
}

// F-0806 crit. 9: an event carries the chat origin of the request, not the one
// of the process that applies it.
func TestApplyQueueKeepsTheRequestsOrigin(t *testing.T) {
	for _, origin := range []string{"", "chat"} {
		repoDir, projDir, _ := queueWork(t)
		card := cardFixture(t, repoDir)
		t.Setenv("CERNE_ORIGIN", origin)
		if _, err := EnqueueLearningsSkip(repoDir, projDir, []string{card}, "r", nil, logNow); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CERNE_ORIGIN", "other")
		apply(t, repoDir)
		events, err := store.ReadEvents(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(events, func(e domain.Event) bool { return e.Type == eventLearningsTriaged })
		if i < 0 || events[i].Payload["origin"] != origin || !events[i].At.Equal(logNow) {
			t.Fatalf("events = %+v, want a triage of origin %q at %v", events, origin, logNow)
		}
	}
}

// F-0806 crit. 4, 8: one fetch covers a whole round, since only the lock's
// holder applies codes: a write on the spot does not wait for one per request.
func TestApplyQueueFetchesOncePerRound(t *testing.T) {
	repoDir, projDir, origin := queueWork(t)
	for _, text := range []string{"a", "b", "c"} {
		mustEnqueueLog(t, repoDir, projDir, text)
	}
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE2_EVENT", trace)
	apply(t, repoDir)
	events, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(events), `"name":"fetch"`); n != 1 {
		t.Fatalf("%d fetches for 3 requests, want 1", n)
	}
	if _, texts := originState(t, origin); !slices.Equal(texts, []string{"a", "b", "c"}) {
		t.Fatalf("log = %q", texts)
	}
}
