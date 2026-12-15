package gitback

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

// The project may sit in a subdirectory of the git repo: git prints
// repo-root paths unless asked for --relative, and the cited paths are
// relative to the project.
func TestLastChangesProjectInSubdir(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(root, "proj", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "proj/a/x.go", "1")
	commitAt(t, root, "one", "2026-01-01T10:00:00Z")
	got, err := LastChanges(filepath.Join(root, "proj"), []string{"a/x.go"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := got["a/x.go"]; !ok || !c.Exists {
		t.Fatalf("got %+v, want a/x.go found and existing", got)
	}
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// F-0619 crit. 7: the steady state is one incremental log over the commits
// since the cached HEAD, never a walk of the older history.
func TestCachedLastChangesIncremental(t *testing.T) {
	dir := t.TempDir()
	gitCmd(t, dir, "init", "-q")
	if err := os.Mkdir(filepath.Join(dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a/x.go", "1")
	writeFile(t, dir, "a/y.go", "1")
	commitAt(t, dir, "one", "2026-01-01T10:00:00Z")
	var logs [][]string
	real := runLog
	runLog = func(d string, args ...string) (string, error) {
		if slices.Contains(args, "log") {
			logs = append(logs, args)
		}
		return real(d, args...)
	}
	defer func() { runLog = real }()
	paths := []string{"a/x.go", "a/y.go"}
	since := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)

	_, cache, err := CachedLastChanges(dir, paths, since, ChangeCache{})
	if err != nil || len(logs) != 1 {
		t.Fatalf("cold: err=%v logs=%d, want 1", err, len(logs))
	}
	head1 := cache.Head

	// Same HEAD: nothing to ask git.
	logs = nil
	if _, _, err := CachedLastChanges(dir, paths, since, cache); err != nil || len(logs) != 0 {
		t.Fatalf("same head: err=%v logs=%d, want 0", err, len(logs))
	}

	for i, d := range []string{"2026-02-01", "2026-03-01", "2026-04-01"} {
		writeFile(t, dir, "a/x.go", string(rune('2'+i)))
		writeFile(t, dir, "a/other.go", string(rune('2'+i)))
		commitAt(t, dir, "c", d+"T10:00:00Z")
	}
	logs = nil
	got, cache2, err := CachedLastChanges(dir, paths, since, cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || !slices.Contains(logs[0], head1+"..HEAD") || slices.ContainsFunc(logs[0], func(a string) bool { return strings.HasPrefix(a, "--since") }) {
		t.Fatalf("warm: logs=%v, want one over %s..HEAD without --since", logs, head1)
	}
	if got["a/x.go"].At.Format(time.DateOnly) != "2026-04-01" || got["a/y.go"].At.Format(time.DateOnly) != "2026-01-01" {
		t.Fatalf("got %+v", got)
	}
	if cache2.Head == head1 {
		t.Fatal("cache must move to the new HEAD")
	}

	// A rewritten history: the cached HEAD is no ancestor, so the window is walked again.
	gitCmd(t, dir, "reset", "-q", "--hard", head1)
	writeFile(t, dir, "a/x.go", "9")
	commitAt(t, dir, "rewrite", "2026-05-01T10:00:00Z")
	logs = nil
	got, _, err = CachedLastChanges(dir, paths, since, cache2)
	if err != nil || len(logs) != 1 || !slices.ContainsFunc(logs[0], func(a string) bool { return strings.HasPrefix(a, "--since") }) {
		t.Fatalf("rewrite: err=%v logs=%v, want one windowed log", err, logs)
	}
	if got["a/x.go"].At.Format(time.DateOnly) != "2026-05-01" {
		t.Fatalf("got %+v", got)
	}
}
