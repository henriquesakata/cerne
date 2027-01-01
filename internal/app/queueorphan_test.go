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
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// orphanCommit leaves in the clone what a queue process that died between
// commit and push leaves: an unsent commit with a request code, holding a log
// entry and an event.
func orphanCommit(t *testing.T, repoDir string) {
	t.Helper()
	if err := store.SaveLogEntry(repoDir, "W-0001", store.LogEntry{Seq: 1, Text: "orphan entry"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent("W-0001", "orphan.event", nil, "local")); err != nil {
		t.Fatal(err)
	}
	changes, err := gitback.WorktreeChanges(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	if _, err := gitback.CommitPaths(repoDir, paths, "cerne: log #1 on W-0001\n\n"+requestMark+"q-dead"); err != nil {
		t.Fatal(err)
	}
}

// originState is a fresh clone of origin: the events' types and the texts of
// W-0001's log, which is what the backend really holds.
func originState(t *testing.T, origin string) (events, texts []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "look")
	if err := gitback.Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	evs, err := store.ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		events = append(events, e.Type)
	}
	log, err := store.LoadLog(dir, "W-0001")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range log {
		texts = append(texts, e.Text)
	}
	return events, texts
}

func wantNoOrphan(t *testing.T, origin string, wantTexts ...string) {
	t.Helper()
	events, texts := originState(t, origin)
	if slices.Contains(events, "orphan.event") || !slices.Equal(texts, wantTexts) {
		t.Fatalf("origin has events %v and log %q, want no orphan and log %q", events, texts, wantTexts)
	}
}

// F-0806 crit. 5: a write on the spot goes back to the remote branch first.
func TestWriteLeavesTheOrphanBehind(t *testing.T) {
	repoDir, projDir, origin := logWork(t)
	orphanCommit(t, repoDir)
	e, err := AppendWorkLog(repoDir, projDir, "W-0001", "", "on the spot", 0, logNow)
	if err != nil || e.Seq != 1 {
		t.Fatalf("entry = %+v, %v, want #1", e, err)
	}
	wantNoOrphan(t, origin, "on the spot")
}

// F-0806 crit. 5: import's commit of the whole clone keeps what import wrote
// and nothing of the orphan.
func TestWholeCloneCommitLeavesTheOrphanBehind(t *testing.T) {
	repoDir, projDir, origin := logWork(t)
	orphanCommit(t, repoDir)
	if err := store.AppendEvent(repoDir, domain.NewEvent("W-0001", "imported.event", nil, "local")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "imported.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncCommitAndPush(repoDir, projDir, "cerne: import 1 document(s)"); err != nil {
		t.Fatal(err)
	}
	wantNoOrphan(t, origin)
	if events, _ := originState(t, origin); !slices.Contains(events, "imported.event") {
		t.Fatalf("events = %v, want the imported one", events)
	}
}

// F-0806 crit. 5: the reconcile entry is given the orphan as its base and the
// clone's event log as a change; the orphan's line must not ride along.
func TestReconcileEntryLeavesTheOrphanBehind(t *testing.T) {
	repoDir, projDir, origin := logWork(t)
	orphanCommit(t, repoDir)
	if err := store.AppendEvent(repoDir, domain.NewEvent("W-0001", "pushed.event", nil, "local")); err != nil {
		t.Fatal(err)
	}
	if err := CommitAndSnapshot(repoDir, projDir, "cerne: compile 1 page(s)"); err != nil {
		t.Fatal(err)
	}
	wantNoOrphan(t, origin)
	if events, _ := originState(t, origin); !slices.Contains(events, "pushed.event") {
		t.Fatalf("events = %v, want the pushed one", events)
	}
}

// F-0806 crit. 5: a read that fast-forwards the clone first does not see the
// orphan either.
func TestLatestReadLeavesTheOrphanBehind(t *testing.T) {
	repoDir, _, _ := logWork(t)
	orphanCommit(t, repoDir)
	var seen int
	if err := readLatest(repoDir, func() error {
		log, err := store.LoadLog(repoDir, "W-0001")
		seen = len(log)
		return err
	}); err != nil || seen != 0 {
		t.Fatalf("read %d entries, %v, want none", seen, err)
	}
}

// F-0806 crit. 5: the index may have taken the orphan in; the next pull must
// not keep it, since the orphan is no ancestor of what comes after.
func TestPullIndexForgetsTheOrphan(t *testing.T) {
	repoDir, projDir, _ := logWork(t)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := store.SaveLogEntry(repoDir, "W-0001", store.LogEntry{Seq: 1, Text: "zebraquartz"}); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitPaths(repoDir, []string{"content/worklogs/W-0001/1.json"}, "cerne: log\n\n"+requestMark+"q-dead"); err != nil {
		t.Fatal(err)
	}
	if err := rebuildIndex(repoDir, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	if hits, _, err := index.SearchWorks(db, "zebraquartz", 10); err != nil || len(hits) != 1 {
		t.Fatalf("the orphan was not indexed: %v, %v", hits, err)
	}
	if err := SyncBackend(repoDir, projDir); err != nil {
		t.Fatal(err)
	}
	if err := PullIndex(repoDir, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	if hits, _, err := index.SearchWorks(db, "zebraquartz", 10); err != nil || len(hits) != 0 {
		t.Fatalf("the index still holds the orphan: %v, %v", hits, err)
	}
}

// F-0806 crit. 5: only a commit with a request code may be discarded.
func TestUnsentCommitWithoutCodeStays(t *testing.T) {
	repoDir, projDir, _ := logWork(t)
	if err := os.WriteFile(filepath.Join(repoDir, "plain.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := gitback.CommitPaths(repoDir, []string{"plain.txt"}, "cerne: something else")
	if err != nil {
		t.Fatal(err)
	}
	if err := SyncBackend(repoDir, projDir); err != nil {
		t.Fatal(err)
	}
	if head, _ := gitback.HeadSHA(repoDir); !strings.EqualFold(head, sha) {
		t.Fatalf("head = %s, want the unsent commit %s", head, sha)
	}
}

// F-0806 crit. 5: a document written over a request's unsent commit was read
// from the commit below it. Another machine's change of the same document is a
// conflict, never overwritten: through the clone (compile) and through the
// base a push names (.docs/ made from the clone while it held that commit).
func TestAWriteOverTheOrphanSeesTheOtherMachine(t *testing.T) {
	for name, write := range map[string]func(repoDir, projDir, orphan string) error{
		"clone": func(repoDir, projDir, _ string) error {
			if err := os.WriteFile(filepath.Join(repoDir, "x.md"), []byte("mine\n"), 0o644); err != nil {
				return err
			}
			return CommitAndSnapshot(repoDir, projDir, "cerne: compile 1 page(s)")
		},
		"push": func(repoDir, projDir, orphan string) error {
			_, conflicts, err := ReconcileCommitPush(repoDir, projDir, orphan, "cerne: push", []FileChange{{Path: "x.md", Content: []byte("mine\n")}})
			if err == nil && len(conflicts) > 0 {
				err = &ConflictError{Conflicts: conflicts}
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, origin := queueWork(t)
			writeRepoFile(t, repoDir, "x.md", "first\n")
			commitBackend(t, repoDir)
			mustEnqueueLog(t, repoDir, projDir, "waits")
			die(t, repoDir, "between commit and push")
			orphan, err := gitback.HeadSHA(repoDir)
			if err != nil {
				t.Fatal(err)
			}
			other := filepath.Join(t.TempDir(), "other")
			if err := gitback.Clone(origin, other); err != nil {
				t.Fatal(err)
			}
			writeRepoFile(t, other, "x.md", "theirs\n")
			commitBackend(t, other)

			var conflict *ConflictError
			if err := write(repoDir, projDir, orphan); !errors.As(err, &conflict) {
				t.Fatalf("err = %v, want a conflict", err)
			}
			look := filepath.Join(t.TempDir(), "look")
			if err := gitback.Clone(origin, look); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(filepath.Join(look, "x.md")); string(got) != "theirs\n" {
				t.Fatalf("x.md on the backend = %q, want what the other machine wrote", got)
			}
			if _, texts := originState(t, origin); !slices.Equal(texts, []string{"waits"}) {
				t.Fatalf("log = %q, want the request once", texts)
			}
		})
	}
}
