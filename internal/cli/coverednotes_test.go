package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/lint"
)

// pushed says by which ways id reaches an agent that works on F-0001: the
// package, the binding index, a command, an edit and a prompt.
func (r checkRig) pushed(t *testing.T, sess, id string) string {
	t.Helper()
	pack, err := execCerne(t, "context", "F-0001", "--dir", r.projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, pack)
	}
	var index strings.Builder
	printTaskIndex(&index, r.projDir, r.repoDir, "F-0001", "", false)
	hook := func(name string, payload map[string]any) string {
		t.Helper()
		payload["session_id"], payload["cwd"] = sess+name, r.projDir
		out, err := execCerneStdin(t, string(mustJSON(t, payload)), "hook", name)
		if err != nil {
			t.Fatalf("hook %s: %v\n%s", name, err, out)
		}
		return out
	}
	outs := []struct{ way, out string }{
		{"package", pack[strings.Index(pack, "## neighbourhood"):]},
		{"index", index.String()},
		{"command", hook("tool-notes", map[string]any{"tool_name": "Bash", "tool_input": map[string]string{"command": "npm publish"}})},
		{"edit", hook("work-gate", map[string]any{"tool_name": "Write", "tool_input": map[string]string{"file_path": filepath.Join(r.projDir, "ui/dist/a.js"), "content": "x"}})},
		{"prompt", hook("prompt-notes", map[string]any{"prompt": "commit the generated bundle of the screen"})},
	}
	var ways []string
	for _, o := range outs {
		if strings.Contains(o.out, id) {
			ways = append(ways, o.way)
		}
	}
	return strings.Join(ways, " ")
}

// F-0819 crit. 1
// F-0754 crit. 3, 4, 5, 6, 9, 18, 20, 22: a note whose check another agent
// tried to break in vain stops being pushed, by every way; any doubt pushes it.
// F-0799 crit. 8: N-0001, which waits for its moment, still comes by its
// command, its file and the prompt.
func TestCoveredNoteIsNotPushed(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	r := checkRig{projDir, repoDir}
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("The CI writes it."), 0o644); err != nil {
		t.Fatal(err)
	}
	run("note", "new", "Never commit the generated bundle of the screen", "--file", body, "--component", "web", "--when", "bash:npm publish", "--when", "edit:ui/dist/**")
	run("note", "new", "Answer in the language of the reader", "--file", body, "--when", "always")
	run("note", "new", "Keep one accent colour", "--file", body, "--component", "web")
	run("feature", "new", "Paint the button", "--context", "x", "--component", "web")
	run("search", "bundle") // builds the index the hooks read
	r.git(t, "init", "-q", "-b", "main")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(projDir, "guard.sh"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		r.git(t, "add", "guard.sh")
	}
	commits := 0
	commit := func() {
		t.Helper()
		commits++
		r.git(t, "commit", "-q", "--allow-empty", "-m", fmt.Sprint(commits))
	}
	check := func(caught bool) {
		t.Helper()
		for _, id := range []string{"N-0001", "N-0002", "N-0003"} {
			m := requestVersionRe.FindStringSubmatch(run("note", "check", id))
			f := filepath.Join(t.TempDir(), "a.json")
			if err := os.WriteFile(f, []byte(fmt.Sprintf(`{"version":%q,"attempts":[{"tried":"x","command":"y","output":"z","caught":%v}]}`, m[1], caught)), 0o644); err != nil {
				t.Fatal(err)
			}
			run("note", "check", id, "--record", f)
		}
	}
	const every, always = "command edit prompt", "package index" // N-0001 waits for its file or command (F-0799)
	step := 0
	expect := func(what, one, two string) {
		t.Helper()
		step++
		if got := r.pushed(t, fmt.Sprintf("s%d-", step), "N-0001"); got != one {
			t.Errorf("%s: N-0001 came by %q, want %q", what, got, one)
		}
		if got := r.pushed(t, fmt.Sprintf("t%d-", step), "N-0002"); got != two {
			t.Errorf("%s: N-0002 came by %q, want %q", what, got, two)
		}
		if got := r.pushed(t, fmt.Sprintf("u%d-", step), "N-0003"); got != two { // a component's, covered along with it
			t.Errorf("%s: N-0003 came by %q, want %q", what, got, two)
		}
	}
	mark := "# " + lint.EnforceMarkWord + " N-0001, N-0002, N-0003"
	expect("no mark", every, always)
	write(mark + "\nexit 1\n")
	commit()
	expect("not checked", every, always)
	check(false)
	expect("an attempt went through", every, always)
	write(mark + "\nexit 2\n")
	commit()
	check(true)
	expect("checked", "", "")

	if out := run("context", "F-0001"); !strings.Contains(out, "3 notes are covered by a check that fails before the push, and come only when linked: cerne note list --covered\n") {
		t.Errorf("the package does not count them:\n%s", out)
	}
	if out := run("note", "list", "--covered"); !strings.Contains(out, "N-0001") || !strings.Contains(out, "N-0002") || strings.Contains(out, "Marked") {
		t.Errorf("list --covered:\n%s", out)
	}
	if out := run("context", "F-0001", "--all"); !strings.Contains(out, "N-0001") || !strings.Contains(out, "N-0002") || strings.Contains(out, "are covered") {
		t.Errorf("--all leaves them out:\n%s", out)
	}
	if out := run("search", "generated bundle"); !strings.Contains(out, "N-0001") {
		t.Errorf("the search lost it:\n%s", out)
	}

	guard := filepath.Join(projDir, "guard.sh")
	kept, err := os.ReadFile(guard)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(guard); err != nil { // no commit, no command of cerne
		t.Fatal(err)
	}
	expect("the check is gone", every, always)
	if err := os.WriteFile(guard, append(kept, "exit 0\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	expect("loosened", every, always)
	if err := os.WriteFile(guard, kept, 0o644); err != nil {
		t.Fatal(err)
	}
	expect("put back", "", "")
	run("note", "errata", "N-0001", "but ui/dist/keep is ours")
	expect("the note changed", every, "")
	write(mark + " (ci)\nexit 2\n")
	commit()
	check(true)
	expect("CI only", every, always)
	write(mark + "\nexit 3\n")
	commit()
	check(true)
	run("note", "link", "N-0001", "--informs", "F-0001")
	expect("linked", "package index", "")
	run("note", "retire", "N-0002", "--reason", "x")
	run("note", "retire", "N-0003", "--reason", "x")
	if out := run("context", "F-0001"); !strings.Contains(out, "1 note is covered by a check") {
		t.Errorf("a retired note is still counted:\n%s", out)
	}
	if err := os.Rename(filepath.Join(projDir, ".git"), filepath.Join(projDir, "git-gone")); err != nil {
		t.Fatal(err)
	}
	expect("the code cannot be read", "package index "+every, "")
}

// F-0819 crit. 1, 11: row 1 decides first at the edit, the command and the
// prompt, so a covered note that rows 6 and 8 would hold is not logged as held.
func TestCoveredNoteIsNotLoggedAsHeld(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	r := checkRig{projDir, repoDir}
	run := func(args ...string) string {
		t.Helper()
		return mustCerne(t, append(args, "--dir", projDir)...)
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("The CI writes it."), 0o644); err != nil {
		t.Fatal(err)
	}
	run("note", "new", "Never commit the generated bundle of the screen", "--file", body, "--component", "web", "--when", "bash:npm publish", "--when", "edit:ui/dist/**")
	run("feature", "new", "Paint the button", "--context", "x", "--component", "web")
	run("search", "bundle") // builds the index the hooks read
	calledNoise(t, repoDir, "N-0001")
	r.git(t, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(projDir, "guard.sh"), []byte("# "+lint.EnforceMarkWord+" N-0001\nexit 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.git(t, "add", "guard.sh")
	r.git(t, "commit", "-q", "-m", "guard")
	m := requestVersionRe.FindStringSubmatch(run("note", "check", "N-0001"))
	answer := filepath.Join(t.TempDir(), "a.json")
	if err := os.WriteFile(answer, []byte(fmt.Sprintf(`{"version":%q,"attempts":[{"tried":"x","command":"y","output":"z","caught":true}]}`, m[1])), 0o644); err != nil {
		t.Fatal(err)
	}
	run("note", "check", "N-0001", "--record", answer)

	if got := r.pushed(t, "held-", "N-0001"); got != "" {
		t.Fatalf("N-0001 came by %q", got)
	}
	log, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "noteheld.ndjson"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "N-0001") {
		t.Errorf("logged as held:\n%s", log)
	}
}
