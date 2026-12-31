package gitback

import (
	"os"
	"path/filepath"
	"testing"
)

func markedCommit(t *testing.T, dir, file, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := CommitPaths(dir, []string{file}, msg)
	if err != nil {
		t.Fatalf("commit %s: %v", file, err)
	}
	return sha
}

func markedClone(t *testing.T) (dir, first string) {
	t.Helper()
	base := t.TempDir()
	origin := filepath.Join(base, "o.git")
	if err := InitBare(origin); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(base, "c")
	if err := Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	first = markedCommit(t, dir, "seed", "seed")
	if err := Push(dir); err != nil {
		t.Fatal(err)
	}
	return dir, first
}

// F-0806 crit. 5: only an unsent commit carrying the mark is dropped, and the
// target keeps the unsent commits below it.
func TestUnsentMarked(t *testing.T) {
	const mark = "Cerne-Request: "
	check := func(dir, want, why string) {
		t.Helper()
		got, err := UnsentMarked(dir, "", mark)
		if err != nil || got != want {
			t.Fatalf("%s: UnsentMarked = %q, %v, want %q", why, got, err, want)
		}
	}
	dir, first := markedClone(t)
	check(dir, "", "clone at the remote")
	markedCommit(t, dir, "a", "plain")
	check(dir, "", "an unsent commit with no mark")
	plain, err := HeadSHA(dir)
	if err != nil {
		t.Fatal(err)
	}
	markedCommit(t, dir, "b", "m\n\n"+mark+"q-1")
	check(dir, plain, "marked on top of a plain one")

	if err := ResetHard(dir, first); err != nil {
		t.Fatal(err)
	}
	markedCommit(t, dir, "c", "m\n\n"+mark+"q-2")
	check(dir, first, "marked on the remote head")
	// The remote moved on: what was read in this clone still comes from first,
	// and going to the remote's tip instead would hide what it changed.
	other := filepath.Join(t.TempDir(), "other")
	origin, err := OriginURL(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	markedCommit(t, other, "e", "plain")
	if err := Push(other); err != nil {
		t.Fatal(err)
	}
	if err := Fetch(dir); err != nil {
		t.Fatal(err)
	}
	check(dir, first, "marked on a commit the remote left behind")
	tip, err := TrackingHeadSHA(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ResetHard(dir, tip); err != nil {
		t.Fatal(err)
	}
	sent := markedCommit(t, dir, "d", "m\n\n"+mark+"q-3")
	if err := Push(dir); err != nil {
		t.Fatal(err)
	}
	check(dir, "", "marked but already on the remote")
	if got, err := UnsentMarked(dir, sent, mark); err != nil || got != "" {
		t.Fatalf("from a sent commit = %q, %v", got, err)
	}
}

// F-0806 crit. 4: the mark is searched from the tip back to the commit the
// request was born on, and everywhere when that commit is not in the history.
func TestCommitHasLine(t *testing.T) {
	dir, first := markedClone(t)
	old := markedCommit(t, dir, "a", "m\n\nCerne-Request: q-old")
	tip := markedCommit(t, dir, "b", "m\n\nCerne-Request: q-new")
	for _, c := range []struct {
		since, line string
		want        bool
	}{
		{first, "Cerne-Request: q-new", true},
		{first, "Cerne-Request: q-old", true},
		{old, "Cerne-Request: q-old", false},
		{"", "Cerne-Request: q-old", true},
		{"0123456789012345678901234567890123456789", "Cerne-Request: q-old", true},
		{"", "Cerne-Request: q-ol", false},
	} {
		got, err := CommitHasLine(dir, tip, c.since, c.line)
		if err != nil || got != c.want {
			t.Fatalf("since %q line %q = %v, %v, want %v", c.since, c.line, got, err, c.want)
		}
	}
}
