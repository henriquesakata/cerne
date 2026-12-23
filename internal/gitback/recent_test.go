package gitback

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0726 crit. 2: the findings are ordered by when their file last changed,
// read from the recent history only: an older file is left undated.
func TestRecentCommitTimes(t *testing.T) {
	base := t.TempDir()
	origin, dir := filepath.Join(base, "origin.git"), filepath.Join(base, "repo")
	if err := InitBare(origin); err != nil {
		t.Fatal(err)
	}
	if err := Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"old.md", "mid.md", "new.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{byte('a' + i)}, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := CommitAndPush(dir, name); err != nil {
			t.Fatal(err)
		}
	}
	got, err := RecentCommitTimes(dir, []string{"old.md", "new.md", "gone.md"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["new.md"].IsZero() {
		t.Fatalf("times = %v, want new.md only", got)
	}
}
