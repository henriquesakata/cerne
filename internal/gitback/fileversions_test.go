package gitback

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// F-0714 crit. 4, 5, 7
func TestFileVersionsKeepsBothSidesOfAParallelWrite(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	for _, d := range []string{"content", "events"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	doc := "content/a b.md"
	n := 0
	write := func(msg, body, event string) string {
		t.Helper()
		n++
		if body != "" {
			writeFile(t, dir, doc, body)
		}
		if event != "" {
			f, err := os.OpenFile(filepath.Join(dir, "events", msg+".ndjson"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			f.WriteString(event + "\n")
			f.Close()
		}
		commitAt(t, dir, msg, "2026-01-0"+string(rune('0'+n))+"T10:00:00Z")
		return run("rev-parse", "HEAD")
	}
	base := write("base", "one\n\n\n", "e-base")
	run("checkout", "-q", "-b", "other")
	theirs := write("theirs", "one\ntheirs\n", "e-theirs")
	run("checkout", "-q", "main")
	mine := write("mine", "mine\none\n", "e-mine")
	run("merge", "-q", "--no-ff", "-X", "ours", "-m", "merge", "other")
	writeFile(t, dir, "content/unrelated.md", "x")
	commitAt(t, dir, "unrelated", "2026-01-08T10:00:00Z")

	vs, err := FileVersions(dir, doc, 0)
	if err != nil {
		t.Fatal(err)
	}
	bySHA := map[string]FileVersion{}
	for _, v := range vs {
		bySHA[v.SHA] = v
	}
	for sha, want := range map[string]struct{ content, before, subject, event string }{
		base:   {"one\n\n\n", "", "base", "e-base"},
		theirs: {"one\ntheirs\n", "one\n\n\n", "theirs", "e-theirs"},
		mine:   {"mine\none\n", "one\n\n\n", "mine", "e-mine"},
	} {
		v, ok := bySHA[sha]
		if !ok {
			t.Fatalf("%s: version lost: %+v", want.subject, vs)
		}
		if string(v.Content) != want.content || string(v.Before) != want.before || v.Subject != want.subject || !slices.Equal(v.Events, []string{want.event}) || v.At.IsZero() {
			t.Errorf("%s: %q %q %q %v %v", want.subject, v.Content, v.Before, v.Subject, v.Events, v.At)
		}
	}
	since, err := FileCommitsSince(dir, mine, doc)
	if err != nil || since[mine] || since[base] || !since[theirs] {
		t.Errorf("since mine: %v %v", since, err)
	}
	if last, err := FileVersions(dir, doc, 1); err != nil || len(last) != 1 || last[0].SHA != mine && last[0].SHA != theirs {
		t.Errorf("limit 1: %v %v", last, err)
	}
	if none, err := FileVersions(dir, "content/none.md", 0); err != nil || len(none) != 0 {
		t.Errorf("unknown path: %v %v", none, err)
	}
}

// The commits go to git on stdin: as arguments, a long history overflows the
// command line (about 800 versions on Windows).
//
// F-0714 crit. 4
func TestAddedLinesTakesManyCommits(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if err := os.Mkdir(filepath.Join(dir, "events"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "events/a", "one\n")
	commitAt(t, dir, "one", "2026-01-01T10:00:00Z")
	sha, err := gitRun(dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	got, err := addedLines(dir, slices.Repeat([]string{sha}, 40000), "events")
	if err != nil || !slices.Equal(got[sha], []string{"one"}) {
		t.Fatalf("%v %v", got, err)
	}
}
