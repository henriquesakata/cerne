package gitback

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	git "github.com/go-git/go-git/v5"
)

// B-0099
func TestTrackedReadsTheIndex(t *testing.T) {
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, _ := repo.Worktree()
	for _, f := range []string{"a/b/tracked.md", "a/untracked.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := wt.Add("a/b/tracked.md"); err != nil {
		t.Fatal(err)
	}
	got, err := Tracked(dir, []string{"a/b/tracked.md", "a/b", "a/untracked.md", "a/b/tracked.md.bak", "z"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a/b/tracked.md", "a/b"}; !slices.Equal(got, want) {
		t.Fatalf("Tracked = %v, want %v", got, want)
	}
}

// B-0099: outside a repository it is an error, the caller's cue to fail open.
func TestTrackedNotRepo(t *testing.T) {
	if _, err := Tracked(t.TempDir(), []string{"a"}); err == nil {
		t.Fatal("want an error outside a repository")
	}
}
