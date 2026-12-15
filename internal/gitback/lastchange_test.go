package gitback

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// commitAt commits dir's changes with a fixed author and committer date.
func commitAt(t *testing.T, dir, msg, date string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", msg}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
			"GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestLastChangesOneCallPerPaths(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if err := os.Mkdir(filepath.Join(dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(name, body string) {
		writeFile(t, dir, name, body)
	}
	put("a/old.go", "1")
	put("a/new.go", "1")
	put("a/gone.go", "1")
	commitAt(t, dir, "one", "2026-01-01T10:00:00Z")
	put("a/new.go", "2")
	commitAt(t, dir, "two", "2026-03-01T10:00:00Z")
	if err := os.Remove(filepath.Join(dir, "a/gone.go")); err != nil {
		t.Fatal(err)
	}
	commitAt(t, dir, "three", "2026-05-01T10:00:00Z")

	calls := 0
	real := runLog
	runLog = func(d string, args ...string) (string, error) { calls++; return real(d, args...) }
	defer func() { runLog = real }()

	// F-0619 crit. 7
	got, err := LastChanges(dir, []string{"a/old.go", "a/new.go", "a/gone.go", "a/never.go", "/releases/tag/v1", "~/.codex/c.toml", "../up/x.go", "u@h.com:o/r.git"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("git log calls = %d, want 1", calls)
	}
	if _, ok := got["a/never.go"]; ok {
		t.Fatalf("a path with no history must be absent: %+v", got)
	}
	want := map[string]struct {
		at     string
		exists bool
	}{
		"a/old.go":  {"2026-01-01", true},
		"a/new.go":  {"2026-03-01", true},
		"a/gone.go": {"2026-05-01", false},
	}
	for p, w := range want {
		c, ok := got[p]
		if !ok || c.At.Format(time.DateOnly) != w.at || c.Exists != w.exists || len(c.SHA) != 40 {
			t.Errorf("%s = %+v, want %+v", p, c, w)
		}
	}
}

// The window of a lint pass is the oldest reference it cares about: a path
// whose last change is older than since is not a change the rule can report.
func TestLastChangesSinceDropsOlderChanges(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	writeFile(t, dir, "old.go", "1")
	commitAt(t, dir, "one", "2026-01-01T10:00:00Z")
	writeFile(t, dir, "new.go", "1")
	commitAt(t, dir, "two", "2026-03-01T10:00:00Z")
	got, err := LastChanges(dir, []string{"old.go", "new.go"}, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["old.go"]; ok || got["new.go"].SHA == "" {
		t.Fatalf("got %+v, want only new.go", got)
	}
}
