package gauntlet

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func lines(n int, tag string) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(tag + " " + strings.Repeat("x", i+1) + "\n")
	}
	return b.String()
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
}

// sizesFixture: the project lives in sub/, its user configured git to print
// relative paths and no renames, and feature/x touches files of every kind.
func sizesFixture(t *testing.T) (project string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "diff.relative", "true")
	git(t, dir, "config", "diff.renames", "false")
	write(t, dir, "sub/grow.go", lines(3, "g"))
	write(t, dir, "sub/shrink.go", lines(5, "s"))
	write(t, dir, "sub/old.go", lines(10, "o"))
	write(t, dir, "sub/del.go", lines(2, "d"))
	commitAll(t, dir, "base")
	git(t, dir, "checkout", "-q", "-b", "feature/x")
	write(t, dir, "sub/new.go", lines(3, "n")+"no newline")
	write(t, dir, "sub/grow.go", lines(5, "g"))
	write(t, dir, "sub/shrink.go", lines(2, "s"))
	git(t, dir, "mv", "sub/old.go", "sub/moved.go")
	write(t, dir, "sub/moved.go", lines(12, "o"))
	git(t, dir, "rm", "-q", "sub/del.go")
	write(t, dir, "sub/bin.dat", "a\x00b\n")
	write(t, dir, "sub/ui/dist/a.js", "noise\n")
	write(t, dir, "sub/docs.lock", "pin\n")
	write(t, dir, "sub/gen/x.txt", "gen\n")
	write(t, dir, "outside.go", "package o\n")
	// Windows may refuse a symlink: the case only checks it is not listed.
	_ = os.Symlink("new.go", filepath.Join(dir, "sub", "link.go"))
	commitAll(t, dir, "feat: x (F-0001)")
	return filepath.Join(dir, "sub")
}

var sizesWant = []FileLines{
	{Path: "sub/new.go", Before: 0, After: 4, New: 4},
	{Path: "sub/grow.go", Before: 3, After: 5, New: 2},
	{Path: "sub/moved.go", Before: 10, After: 12, New: 2},
}

func TestDiffSizes(t *testing.T) { // F-0773 crit. 1, 4
	dir := sizesFixture(t)
	got, err := DiffSizes(dir, "", "", []string{"gen/*"}, "")
	if err != nil || !slices.Equal(got, sizesWant) {
		t.Fatalf("DiffSizes = %+v, %v; want %+v", got, err, sizesWant)
	}
	git(t, dir, "checkout", "-q", "main")
	got, err = DiffSizes(dir, "", "", []string{"gen/*"}, "feature/x")
	if err != nil || !slices.Equal(got, sizesWant) {
		t.Fatalf("DiffSizes at ref = %+v, %v; want %+v", got, err, sizesWant)
	}
}

func TestCommitSizes(t *testing.T) { // F-0773 crit. 1, 4
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "grow.go", lines(3, "g"))
	write(t, dir, "old.go", lines(10, "o"))
	commitAll(t, dir, "base")
	write(t, dir, "a.go", lines(3, "a"))
	write(t, dir, "gone.go", lines(3, "z"))
	write(t, dir, "grow.go", lines(4, "g"))
	write(t, dir, "bin.dat", "a\x00b\n")
	write(t, dir, "docs.lock", "pin\n")
	commitAll(t, dir, "feat: one (F-0001)")
	write(t, dir, "other.go", lines(9, "p"))
	commitAll(t, dir, "feat: another card")
	write(t, dir, "a.go", lines(5, "a"))
	write(t, dir, "grow.go", lines(6, "g"))
	git(t, dir, "mv", "old.go", "moved.go")
	write(t, dir, "moved.go", lines(11, "o"))
	git(t, dir, "rm", "-q", "gone.go")
	commitAll(t, dir, "feat: two (F-0001)")
	_, commits, _, _, err := FeatureCommits(dir, "", "", "F-0001", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []FileLines{
		{Path: "a.go", Before: 0, After: 5, New: 5},
		{Path: "grow.go", Before: 3, After: 6, New: 3},
		{Path: "moved.go", Before: 10, After: 11, New: 1},
	}
	if got, err := CommitSizes(dir, commits, nil); err != nil || !slices.Equal(got, want) {
		t.Fatalf("CommitSizes = %+v, %v; want %+v", got, err, want)
	}
}

// A card whose first commit is the repository's first has nothing before it.
func TestCommitSizesRootCommit(t *testing.T) { // F-0773 crit. 1
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "log.showroot", "false")
	write(t, dir, "a.go", lines(2, "a"))
	commitAll(t, dir, "feat: first (F-0001)")
	_, commits, _, _, err := FeatureCommits(dir, "", "", "F-0001", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []FileLines{{Path: "a.go", After: 2, New: 2}}
	if got, err := CommitSizes(dir, commits, nil); err != nil || !slices.Equal(got, want) {
		t.Fatalf("CommitSizes = %+v, %v; want %+v", got, err, want)
	}
}
