package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
)

// teammatePush writes a note from a separate clone of origin and pushes it:
// a backend change this machine's index has not seen.
func teammatePush(t *testing.T, origin, id, title string) {
	t.Helper()
	mate := filepath.Join(t.TempDir(), "mate")
	if err := gitback.Clone(origin, mate); err != nil {
		t.Fatalf("clone mate: %v", err)
	}
	if _, err := saveNote(mate, id, title)(); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(mate, "note "+id); err != nil {
		t.Fatalf("mate push: %v", err)
	}
}

// F-0575 crit. 3: a refresh that moved the clone leaves the index behind;
// CatchUpIndex brings it to the clone's HEAD, incrementally.
func TestCatchUpIndexFollowsClone(t *testing.T) {
	origin, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	plantSentinel(t, repoDir)
	teammatePush(t, origin, "N-0002", "nota do colega")
	if err := gitback.SafePullNow(repoDir); err != nil {
		t.Fatal(err)
	}
	if indexHas(t, repoDir, "N-0002") {
		t.Fatal("fixture: the fetch alone already indexed N-0002")
	}

	CatchUpIndex(repoDir)

	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := index.IndexedHead(project.IndexPathForRepo(repoDir)); !ok || got != head {
		t.Fatalf("IndexedHead = %q, %v; want the clone head %q", got, ok, head)
	}
	if !indexHas(t, repoDir, "N-0002") {
		t.Fatal("N-0002 not found after the catch-up")
	}
	if !indexHas(t, repoDir, "ZZ-0001") {
		t.Fatal("the catch-up rebuilt the index whole instead of updating the changed entities")
	}
}

// F-0575 crit. 3: with the index already at HEAD the catch-up writes nothing,
// and with no index yet it creates none (the readers build it on first use).
func TestCatchUpIndexNoopCases(t *testing.T) {
	_, repoDir, projDir, _ := remintFixture(t)
	dbPath := project.IndexPathForRepo(repoDir)

	CatchUpIndex(repoDir)
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("no index yet: CatchUpIndex created %s (err %v)", dbPath, err)
	}

	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	before, ok, err := index.SyncedAt(dbPath)
	if err != nil || !ok {
		t.Fatalf("SyncedAt: %v %v", ok, err)
	}
	time.Sleep(10 * time.Millisecond)
	CatchUpIndex(repoDir)
	after, _, _ := index.SyncedAt(dbPath)
	if !after.Equal(before) {
		t.Fatalf("index at HEAD was rewritten: synced_at %v -> %v", before, after)
	}
}

// F-0575 crit. 3 (critic C1): the catch-up runs under the backend lock. A
// SafePull resetting the clone moves HEAD before the files; indexing in that
// window would stamp the new head on the old content and miss the fetched
// entity for good.
func TestCatchUpIndexWaitsForBackendLock(t *testing.T) {
	origin, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	teammatePush(t, origin, "N-0002", "nota do colega")
	if err := gitback.SafePullNow(repoDir); err != nil {
		t.Fatal(err)
	}
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		_ = gitback.WithLock(gitback.LockPath(repoDir), func() error { close(held); <-release; return nil })
	}()
	<-held
	go func() { CatchUpIndex(repoDir); close(done) }()
	select {
	case <-done:
		t.Fatal("CatchUpIndex ran while another process held the clone")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("CatchUpIndex never ran after the lock was released")
	}
	if !indexHas(t, repoDir, "N-0002") {
		t.Fatal("N-0002 not indexed after the lock was released")
	}
}

// B-0105: a write's index refresh that runs after another process moved the
// clone past the write must not stamp a head whose changes it never indexed —
// the next catch-up would trust that stamp and miss the teammate's entity
// for good.
func TestWriteRefreshAfterCloneMovedKeepsTeammateEntity(t *testing.T) {
	origin, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	// The index must be stamped at h1: with no stamp the late refresh rebuilds
	// whole and the test would pass without the fix.
	h1, err := gitback.HeadSHA(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := index.IndexedHead(project.IndexPathForRepo(repoDir)); !ok || got != h1 {
		t.Fatalf("fixture: IndexedHead = %q, %v; want h1 %q", got, ok, h1)
	}
	// Our write lands at h2; its index refresh has not run yet.
	if _, err := saveNote(repoDir, "N-0002", "nossa escrita")(); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "note N-0002"); err != nil {
		t.Fatal(err)
	}
	// Meanwhile a teammate pushes, and another process here fast-forwards.
	teammatePush(t, origin, "N-0003", "nota do colega")
	if err := gitback.SafePullNow(repoDir); err != nil {
		t.Fatal(err)
	}

	refreshIndex(repoDir, true) // the write's refresh, late
	CatchUpIndex(repoDir)       // the next read refresh

	for _, id := range []string{"N-0002", "N-0003"} {
		if !indexHas(t, repoDir, id) {
			t.Fatalf("%s missing from the index after the write refresh and a catch-up", id)
		}
	}
}

// F-0575 crit. 3 (B-0105 critic C3): a catch-up whose index cannot be
// refreshed says so once through IndexNotice, as a write's refresh does.
func TestCatchUpIndexFailureTellsIndexNotice(t *testing.T) {
	origin, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	teammatePush(t, origin, "N-0002", "nota do colega")
	if err := gitback.SafePullNow(repoDir); err != nil {
		t.Fatal(err)
	}
	db := project.IndexPathForRepo(repoDir)
	if err := os.Chmod(db, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(db, 0o644) })
	var notices int
	IndexNotice = func(error) { notices++ }
	t.Cleanup(func() { IndexNotice = func(error) {} })

	CatchUpIndex(repoDir)

	if notices != 1 {
		t.Fatalf("IndexNotice calls = %d, want 1", notices)
	}
}
