package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// addNote is a mutate that registers a note in the base.
func addNote(title string) func(string) (string, error) {
	return func(repoDir string) (string, error) {
		n, err := createNoteLocked(repoDir, noteInput{title: title, body: "# " + title + "\n\nbody\n"})
		return "add " + n.ID, err
	}
}

// onServer is the titles of the notes the owner sees on its server.
func (o linkedOwner) onServer() map[string]string {
	o.t.Helper()
	dir := filepath.Join(o.t.TempDir(), "see")
	if err := gitback.Clone(o.origin, dir); err != nil {
		o.t.Fatal(err)
	}
	notes, err := store.LoadAllNotes(dir)
	if err != nil {
		o.t.Fatal(err)
	}
	got := map[string]string{}
	for _, n := range notes {
		got[n.ID] = n.Title
	}
	return got
}

func (o linkedOwner) head() string {
	o.t.Helper()
	refs, err := gitback.RemoteRefs(o.origin)
	if err != nil {
		o.t.Fatal(err)
	}
	return refs["refs/heads/main"]
}

// F-0767 crit. 4, 11: a write goes from a clone of its own to the base's
// server, and the read copy follows.
func TestPromoteWriteBasePublishes(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	read := openOne(t, dir).RepoDir

	if err := writeBase(dir, o.base("plat"), addNote("timeouts everywhere")); err != nil {
		t.Fatal(err)
	}
	if got := o.onServer()["N-0002"]; got != "timeouts everywhere" {
		t.Fatalf("server holds %q", got)
	}
	b := openOne(t, dir)
	if b.RepoDir == read {
		t.Fatal("the read copy did not follow")
	}
	if _, err := store.LoadNote(b.RepoDir, "N-0002"); err != nil {
		t.Fatal(err)
	}
	write, err := filepath.Glob(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "linked", "*", "write", "repo"))
	if err != nil || len(write) != 1 {
		t.Fatalf("write clone: %v %v", write, err)
	}
}

// F-0767 crit. 11: a commit a crash left in the write clone is discarded, never
// pushed: only what the server has counts.
func TestPromoteWriteBaseDiscardsALocalCommit(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	reconcileHookBeforePush = func(int) { panic("crash before the push") }
	func() {
		defer func() { _ = recover(); reconcileHookBeforePush = nil }()
		_ = writeBase(dir, o.base("plat"), addNote("left behind by the crash"))
	}()
	if len(o.onServer()) != 1 {
		t.Fatalf("the crash published: %v", o.onServer())
	}
	if err := writeBase(dir, o.base("plat"), addNote("after the crash")); err != nil {
		t.Fatal(err)
	}
	got := o.onServer()
	if len(got) != 2 || got["N-0002"] != "after the crash" {
		t.Fatalf("server holds %v", got)
	}
}

// F-0767 crit. 11: another machine publishes between this one's mint and push:
// the push is refused, the mutate runs again on the new tip and mints again.
func TestPromoteWriteBaseRunsAgainOnTheNewTip(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	mine := os.Getenv("CERNE_CACHE_DIR")
	other := t.TempDir()
	runs := 0
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		_ = os.Setenv("CERNE_CACHE_DIR", other)
		defer func() { _ = os.Setenv("CERNE_CACHE_DIR", mine) }()
		if err := writeBase(dir, o.base("plat"), addNote("from the other machine")); err != nil {
			t.Error(err)
		}
	}
	defer func() { reconcileHookBeforePush = nil }()
	err := writeBase(dir, o.base("plat"), func(repoDir string) (string, error) {
		runs++
		return addNote("from this machine")(repoDir)
	})
	if err != nil {
		t.Fatal(err)
	}
	got := o.onServer()
	if runs != 2 || got["N-0002"] != "from the other machine" || got["N-0003"] != "from this machine" {
		t.Fatalf("runs %d, server %v", runs, got)
	}
}

// rejectPushes makes the bare repository at origin refuse every push.
func rejectPushes(t *testing.T, origin string) {
	t.Helper()
	hook := filepath.Join(origin, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'you may not write here' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// F-0767 crit. 12: a base that refuses the push says so, and keeps what it had.
func TestPromoteWriteBaseRefused(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	rejectPushes(t, o.origin)
	head := o.head()
	err := writeBase(dir, o.base("plat"), addNote("not allowed"))
	if !errors.Is(err, ErrBaseWrite) {
		t.Fatalf("err = %v, want ErrBaseWrite", err)
	}
	if o.head() != head {
		t.Fatal("the base changed")
	}
}

// F-0767 crit. 11: the write goes to the branch of the link.
func TestPromoteWriteBaseBranchOfTheLink(t *testing.T) {
	o := newLinkedOwner(t, "first")
	if out, err := exec.Command("git", "-C", o.clone, "push", "-q", "origin", "main:shared").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lb := o.base("plat")
	lb.Branch = "shared"
	dir := linkedReader(t)
	main := o.head()
	if err := writeBase(dir, lb, addNote("on the shared branch")); err != nil {
		t.Fatal(err)
	}
	refs, err := gitback.RemoteRefs(o.origin)
	if err != nil {
		t.Fatal(err)
	}
	if refs["refs/heads/main"] != main || refs["refs/heads/shared"] == main {
		t.Fatalf("refs %v", refs)
	}
}
