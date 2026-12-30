package gitback

import (
	"errors"
	"reflect"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// commitAll stages every path in files (write + add) and commits, returning the
// new HEAD sha.
func commitAll(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatalf("PlainOpen: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	for name, content := range files {
		writeFile(t, dir, name, content)
		if _, err := wt.Add(name); err != nil {
			t.Fatalf("Add %s: %v", name, err)
		}
	}
	sig := &object.Signature{Name: "t", Email: "t@t", When: time.Now()}
	h, err := wt.Commit("change", &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return h.String()
}

func TestChangedPaths(t *testing.T) {
	dir := initRepoWith(t, map[string]string{"a.go": "1", "b.go": "1"})
	from := headOf(t, dir)
	// Modify a.go, leave b.go, add c.go.
	to := commitAll(t, dir, map[string]string{"a.go": "2", "c.go": "1"})

	got, err := ChangedPaths(dir, from, to)
	if err != nil {
		t.Fatalf("ChangedPaths: %v", err)
	}
	want := []string{"a.go", "c.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedPaths = %v, want %v", got, want)
	}
}

func TestChangedPathsNoBaseline(t *testing.T) {
	dir := initRepoWith(t, map[string]string{"a.go": "1"})
	to := headOf(t, dir)

	if _, err := ChangedPaths(dir, "", to); !errors.Is(err, ErrNoBaseline) {
		t.Fatalf("empty from: err = %v, want ErrNoBaseline", err)
	}
	if _, err := ChangedPaths(dir, "0000000000000000000000000000000000000000", to); !errors.Is(err, ErrNoBaseline) {
		t.Fatalf("unknown from: err = %v, want ErrNoBaseline", err)
	}
}

// F-0805 crit. 15: the git binary and the go-git fallback name the same paths
// (added, edited, removed, both sides of a rename, accents unquoted), and both
// answer ErrNoBaseline for a commit the repo does not have.
func TestChangedPathsSameWithAndWithoutGitBinary(t *testing.T) {
	requireGitBin(t)
	dir := initRepoWith(t, map[string]string{"keep.md": "k", "edit.md": "1", "gone.md": "g", "old name.md": "the same body of the renamed file"})
	from := headOf(t, dir)
	for _, args := range [][]string{{"mv", "old name.md", "novo nome.md"}, {"rm", "-q", "gone.md"}} {
		if _, err := gitRun(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	to := commitAll(t, dir, map[string]string{"edit.md": "2", "decisão.md": "d"})
	want := []string{"decisão.md", "edit.md", "gone.md", "novo nome.md", "old name.md"}
	unknown := "1234567890123456789012345678901234567890"
	for _, name := range []string{"git binary", "go-git"} {
		if name == "go-git" {
			withoutGitBin(t)
		}
		got, err := ChangedPaths(dir, from, to)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ChangedPaths = %q, %v, want %q", name, got, err, want)
		}
		for _, bad := range []string{unknown, to[:12], "-x"} {
			if _, err := ChangedPaths(dir, bad, to); !errors.Is(err, ErrNoBaseline) {
				t.Errorf("%s: from %q: err = %v, want ErrNoBaseline", name, bad, err)
			}
		}
		if _, err := ChangedPaths(t.TempDir(), from, to); err == nil || errors.Is(err, ErrNoBaseline) {
			t.Errorf("%s: not a repository: err = %v, want a plain error", name, err)
		}
	}
}

// F-0805 crit. 15: with or without the binary, a blob is its exact bytes, and
// nil when the commit does not have it.
func TestReadBlobsSameWithAndWithoutGitBinary(t *testing.T) {
	requireGitBin(t)
	dir := initRepoWith(t, map[string]string{"a.md": "um\n\n", "vazio.md": "", "decisão.md": "d"})
	head := headOf(t, dir)
	specs := []string{head + ":a.md", head + ":vazio.md", head + ":decisão.md", head + ":none.md"}
	want := [][]byte{[]byte("um\n\n"), {}, []byte("d"), nil}
	for _, name := range []string{"git binary", "go-git"} {
		if name == "go-git" {
			withoutGitBin(t)
		}
		got, err := ReadBlobs(dir, specs)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ReadBlobs = %q, %v, want %q", name, got, err, want)
		}
	}
}
