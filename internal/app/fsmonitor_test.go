package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/harness"
)

// deafWatcher turns on, in dir, a git file watcher that leaves the file asked
// when git asks it and answers only once hold is gone.
func deafWatcher(t *testing.T, dir string) (asked, hold string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the watcher is a shell script")
	}
	run := t.TempDir()
	asked, hold = filepath.Join(run, "asked"), filepath.Join(run, "hold")
	hook := filepath.Join(run, "watcher")
	script := "#!/bin/sh\necho >'" + asked + "'\nwhile [ -e '" + hold + "' ]; do sleep 0.1; done\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	gitDo(t, dir, "config", "core.fsmonitor", hook)
	return asked, hold
}

// B-0194: git waits for its file watcher with no deadline, so no read of the
// project's checkout may ask it.
func TestNoCheckoutReadAsksTheFileWatcher(t *testing.T) {
	dir := t.TempDir()
	gitDo(t, dir, "init", "-q", "-b", "main")
	put(t, dir, "a.go", "CLAUDE.md")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "x")
	head := gitOut(t, dir, "rev-parse", "HEAD")
	asked, hold := deafWatcher(t, dir)
	old := uniqueBudget
	uniqueBudget = time.Minute // so that git gets to ask before the deadline ends it
	t.Cleanup(func() { uniqueBudget = old })

	for name, read := range map[string]func() error{
		"versioned files":   func() error { _, err := versionedFiles(dir); return err },
		"lint's file list":  func() error { _, err := gitLsFiles(context.Background(), dir); return err },
		"check marks":       func() error { _, err := enforceGrep(dir, ""); return err },
		"note citations":    func() error { _, err := noteCiteLines(context.Background(), dir, []string{"N-0001"}); return err },
		"unique file name":  func() error { UniqueNames(context.Background(), dir)("a.go"); return nil },
		"delivery":          func() error { _, err := gauntlet.ReadDelivery(dir, "main"); return err },
		"tracked files":     func() error { _, err := gauntlet.TrackedFiles(dir); return err },
		"instruction files": func() error { _, err := harness.ProjectInstructionFiles(dir); return err },
		"files aside":       func() error { _, err := gitback.FilesAside(dir); return err },
		"changed paths":     func() error { _, err := gitback.ChangedPaths(dir, head, head); return err },
	} {
		t.Run(name, func(t *testing.T) {
			os.Remove(asked)
			if err := os.WriteFile(hold, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- read() }()
			var err error
			for waiting := true; waiting; {
				select {
				case err = <-done:
					waiting = false
				case <-time.After(20 * time.Millisecond):
					if _, e := os.Stat(asked); e == nil {
						os.Remove(hold) // git asked: that is the failure, so let it end
					}
				}
			}
			if err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(asked); err == nil {
				t.Error("git asked the file watcher")
			}
		})
	}
}

// B-0194: without the watcher, a git status that saves the index drops the
// watcher's data from it, and the person's next git command pays for it.
func TestNoCheckoutReadRewritesTheIndex(t *testing.T) {
	dir := t.TempDir()
	gitDo(t, dir, "init", "-q", "-b", "main")
	put(t, dir, "a.go")
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "x")
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour) // a stale stat makes git status refresh the index
	if err := os.Chtimes(filepath.Join(dir, "a.go"), later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := gauntlet.ReadDelivery(dir, "main"); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(index); err != nil || string(after) != string(before) {
		t.Fatalf("the read rewrote the index (err %v)", err)
	}
}
