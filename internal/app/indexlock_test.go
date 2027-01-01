package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// B-0106: every build of the index goes through artifact.go, under the backend
// lock. A build outside it can read the clone mid-reset of another process's
// SafePull and stamp the new head on the old content, which every later
// refresh then trusts.
func TestNoIndexBuildOutsideTheLock(t *testing.T) {
	// The Go code only: walking the repo root would enter the session
	// worktrees under .claude/ in the main checkout, other branches' code.
	for _, root := range []string{filepath.Join("..", "..", "internal"), filepath.Join("..", "..", "cmd")} {
		noIndexBuildIn(t, root)
	}
}

func noIndexBuildIn(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(p)
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") ||
			strings.Contains(slash, "internal/index/") || strings.HasSuffix(slash, "internal/app/artifact.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, call := range []string{"index.Rebuild(", "index.Update("} {
			if strings.Contains(string(b), call) {
				t.Errorf("%s calls %s outside the backend lock: build the index through app.EnsureIndex or rebuildIndex (whole) or refreshIndex (incremental, internal/app/artifact.go)", p, call)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// B-0197: a whole build may outlast the age at which a lock is stolen, so every
// function that does one holds the lock renewed.
func TestWholeIndexBuildsRenewTheLock(t *testing.T) {
	b, err := os.ReadFile("artifact.go")
	if err != nil {
		t.Fatal(err)
	}
	builds := 0
	for _, fn := range strings.Split(string(b), "\nfunc ")[1:] {
		if !strings.Contains(fn, "index.Rebuild(") {
			continue
		}
		builds++
		if name, _, _ := strings.Cut(fn, "("); !strings.Contains(fn, "gitback.WithLockRenewed(") {
			t.Errorf("%s builds the index whole under a lock it does not renew", name)
		}
	}
	if builds == 0 {
		t.Fatal("no whole build found in artifact.go")
	}
}

// B-0106: a whole build waits for the backend lock another process holds,
// then builds the index at the clone's content.
func TestRebuildIndexWaitsForBackendLock(t *testing.T) {
	_, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	dbPath := project.IndexPathForRepo(repoDir)
	if err := os.Remove(dbPath); err != nil {
		t.Fatal(err)
	}
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		_ = gitback.WithLock(gitback.LockPath(repoDir), func() error { close(held); <-release; return nil })
	}()
	<-held
	var err error
	go func() { err = rebuildIndex(repoDir, dbPath, time.Now()); close(done) }()
	select {
	case <-done:
		t.Fatal("rebuildIndex ran while another process held the clone")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("rebuildIndex never ran after the lock was released")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !indexHas(t, repoDir, "N-0001") {
		t.Fatal("N-0001 not indexed by the rebuild")
	}
}
