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

// cardSizes is CommitSizes over the commits citing F-0001 on main.
func cardSizes(t *testing.T, dir string) []FileLines {
	t.Helper()
	_, commits, _, _, err := FeatureCommits(dir, "", "", "F-0001", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := CommitSizes(dir, commits, nil)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The card's commits on branches merged later: no one commit holds every file.
func TestCommitSizesParallelBranches(t *testing.T) { // F-0773 crit. 1
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "base.txt", "base\n")
	commitAll(t, dir, "base")
	git(t, dir, "checkout", "-q", "-b", "a")
	write(t, dir, "from_a.go", lines(30, "a"))
	write(t, dir, "shared.go", lines(3, "s"))
	commitAll(t, dir, "feat: a (F-0001)")
	git(t, dir, "checkout", "-q", "-b", "b", "main")
	write(t, dir, "from_b.go", lines(4, "b"))
	commitAll(t, dir, "feat: b (F-0001)")
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge a", "a")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge b", "b")
	want := []FileLines{
		{Path: "from_a.go", After: 30, New: 30},
		{Path: "from_b.go", After: 4, New: 4},
		{Path: "shared.go", After: 3, New: 3},
	}
	if got := cardSizes(t, dir); !slices.Equal(got, want) {
		t.Fatalf("CommitSizes = %+v; want %+v", got, want)
	}
}

// Another card renames a file between two commits of the card.
func TestCommitSizesRenamedByAnotherCard(t *testing.T) { // F-0773 crit. 1
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "base.txt", "base\n")
	commitAll(t, dir, "base")
	write(t, dir, "x.go", lines(8, "x"))
	commitAll(t, dir, "feat: one (F-0001)")
	git(t, dir, "mv", "x.go", "y.go")
	commitAll(t, dir, "refactor: another card")
	write(t, dir, "z.go", lines(2, "z"))
	commitAll(t, dir, "feat: two (F-0001)")
	want := []FileLines{{Path: "x.go", After: 8, New: 8}, {Path: "z.go", After: 2, New: 2}}
	if got := cardSizes(t, dir); !slices.Equal(got, want) {
		t.Fatalf("CommitSizes = %+v; want %+v", got, want)
	}
}

// addedIn counts the lines a patch adds to path, -1 when it does not name it.
func addedIn(patch, path string) int {
	n, in := -1, false
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			if in = strings.HasSuffix(l, " b/"+path); in && n < 0 {
				n = 0
			}
		case in && strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++ "):
			n++
		}
	}
	return n
}

// With the user's diff.relative and diff.renames=false, the table and every
// diff of the bundle still name the same files with the same new lines.
func TestDiffsAgreeWithTheTable(t *testing.T) { // F-0773 crit. 1
	dir := sizesFixture(t)
	branch, _, err := Diff(dir, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	delta, err := DeltaDiff(dir, "main", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	card, commits, _, _, err := FeatureCommits(dir, "feature/x", "", "F-0001", nil)
	if err != nil {
		t.Fatal(err)
	}
	table, err := DiffSizes(dir, "", "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	cardTable, err := CommitSizes(dir, commits, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, patch string
		files       []FileLines
	}{{"branch", branch, table}, {"delta", delta, table}, {"commits", card, cardTable}} {
		for _, f := range tc.files {
			if got := addedIn(tc.patch, f.Path); got != f.New {
				t.Errorf("%s: %s: the diff adds %d lines, the table says %d", tc.name, f.Path, got, f.New)
			}
		}
		if len(tc.files) == 0 {
			t.Errorf("%s: empty table", tc.name)
		}
	}
}
