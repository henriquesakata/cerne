package gitback

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// F-0805 crit. 16: a hard link made and removed over the clone's files only
// moves their ctime, and no later git command on the clone re-reads them.
func TestResetIgnoresCtimeOfLinkedFiles(t *testing.T) {
	requireGitBin(t)
	dir := initRepoWith(t, map[string]string{"a.md": "um", "b.md": "dois"})
	head := headOf(t, dir)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, name := range []string{"a.md", "b.md"} {
		if err := os.Chtimes(filepath.Join(dir, name), past, past); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitRun(dir, "update-index", "--refresh"); err != nil {
		t.Fatal(err)
	}
	// git compares ctime by the second: the links must fall in a later one.
	// Nothing is asserted on the clock; a slower machine only waits longer.
	time.Sleep(1100 * time.Millisecond)
	links := t.TempDir()
	for _, name := range []string{"a.md", "b.md"} {
		link := filepath.Join(links, name)
		if err := os.Link(filepath.Join(dir, name), link); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	if err := ResetHard(dir, head); err != nil {
		t.Fatal(err)
	}
	// A reset that distrusts a file writes it again, with the time of now.
	for _, name := range []string{"a.md", "b.md"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(past) {
			t.Errorf("%s was rewritten by the reset: mtime %v, want %v", name, fi.ModTime(), past)
		}
	}
}
