package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

type checkRig struct{ projDir, repoDir string }

// newCheckRig is a project with one note about a rule, on a git repository.
func newCheckRig(t *testing.T) checkRig {
	t.Helper()
	projDir, _, repoDir := setupProject(t)
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("Never commit ui/dist: the CI writes it."), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "note", "new", "ui/dist is not committed", "--file", body, "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	r := checkRig{projDir, repoDir}
	r.git(t, "init", "-q", "-b", "main")
	return r
}

func (r checkRig) git(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", r.projDir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r checkRig) hook(t *testing.T, name, tool, agent string, input map[string]string) {
	t.Helper()
	p, _ := json.Marshal(map[string]any{"session_id": "S1", "agent_id": agent, "cwd": r.projDir, "tool_name": tool, "tool_input": input})
	if out, err := execCerneStdin(t, string(p), "hook", name); err != nil {
		t.Fatalf("hook %s: %v\n%s", name, err, out)
	}
}

// write is the mark written by agent with the edit tool, as the harness does it:
// the hook speaks, then the file changes.
func (r checkRig) write(t *testing.T, agent, file, text string) {
	t.Helper()
	path := filepath.Join(r.projDir, file)
	r.hook(t, "work-gate", "Write", agent, map[string]string{"file_path": path, "content": text})
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	r.git(t, "add", file)
}

var requestVersionRe = regexp.MustCompile(`"version": "(\w+)"`)

func (r checkRig) version(t *testing.T) string {
	t.Helper()
	out, err := execCerne(t, "note", "check", "N-0001", "--dir", r.projDir)
	m := requestVersionRe.FindStringSubmatch(out)
	if err != nil || m == nil {
		t.Fatalf("no version in the request (%v):\n%s", err, out)
	}
	return m[1]
}

func (r checkRig) record(t *testing.T, agent string, caught bool) (string, error) {
	t.Helper()
	return r.recordAt(t, r.version(t), agent, caught)
}

func (r checkRig) recordAt(t *testing.T, version, agent string, caught bool) (string, error) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "attempts.json")
	if err := os.WriteFile(f, []byte(fmt.Sprintf(`{"version":%q,"attempts":[{"tried":"committed dist","command":"git commit","output":"refused","caught":%v}]}`, version, caught)), 0o644); err != nil {
		t.Fatal(err)
	}
	r.hook(t, "tool-notes", "Bash", agent, map[string]string{"command": "cerne note check N-0001 --record " + f})
	return execCerne(t, "note", "check", "N-0001", "--record", f, "--dir", r.projDir)
}

func (r checkRig) check(t *testing.T) *store.RuleCheck {
	t.Helper()
	c, err := store.LoadRuleChecks(r.repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	return c.Of("guard.sh")
}

func guardText(rest string) string {
	return "#!/bin/sh\n# " + lint.EnforceMarkWord + " N-0001\n" + rest + "\n"
}

func asAgent(t *testing.T) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "S1")
}

// F-0754 crit. 18, 20, 21, 22, 23: who wrote the mark is refused, a subagent of
// the same session is not, and a change asks for a new check.
func TestNoteCheckIsRecordedByAnotherAgent(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	show := func(want string) {
		t.Helper()
		out, err := execCerne(t, "show", "N-0001", "--dir", r.projDir)
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("show lacks %q (%v):\n%s", want, err, out)
		}
	}
	show("enforced by: guard.sh:2 (before the push), not checked by another agent yet")
	if out, err := r.record(t, "", true); err == nil || !strings.Contains(err.Error(), "another agent") || r.check(t) != nil {
		t.Fatalf("the author recorded it: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "human") // still the session of the author
	if out, err := r.record(t, "", true); err == nil || !strings.Contains(err.Error(), "another agent") {
		t.Fatalf("the author recorded it as a person: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	if out, err := r.record(t, "sub1", true); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	k := r.check(t)
	if k == nil || !k.Caught || k.MarkAuthor != store.MarkAuthorOther || k.Session != "S1" || k.Agent != "sub1" || len(k.Attempts) != 1 {
		t.Fatalf("check = %+v", k)
	}
	show("enforced by: guard.sh:2 (before the push), checked on ")
	show("caught: committed dist")
	r.write(t, "", "guard.sh", guardText("exit 0")) // loosened, the mark still there
	show("changed since the check")

	// A try at one version is not recorded for the next.
	tried := r.version(t)
	r.write(t, "", "guard.sh", guardText("exit 0 # looser"))
	if out, err := r.recordAt(t, tried, "sub1", true); err == nil || !strings.Contains(err.Error(), "changed since the request") {
		t.Errorf("a try at the old check counted for the new one: %v\n%s", err, out)
	}
	show("changed since the check")

	// The one who checks may put the file back or break it: the mark was there.
	r.write(t, "sub2", "guard.sh", guardText("exit 2"))
	if out, err := r.record(t, "sub2", false); err != nil || !strings.Contains(out, "went through") {
		t.Fatalf("%v\n%s", err, out)
	}
	show("an attempt went through")
	if out, err := r.record(t, "sub3", true); err == nil || !strings.Contains(err.Error(), "change the check first") {
		t.Errorf("a clean record covered the hole: %v\n%s", err, out)
	}
	r.write(t, "", "guard.sh", guardText("exit 3"))
	if out, err := r.record(t, "sub3", true); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := execCerne(t, "note", "errata", "N-0001", "ui/dist/keep is fine", "--dir", r.projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	show("changed since the check")
}

// F-0754 crit. 21: a mark written by a shell command that names it has an
// author too; one the hooks did not see has none, and the output says so.
func TestNoteCheckMarkAuthorFromTheShell(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	cmd := map[string]string{"command": "printf '# " + lint.EnforceMarkWord + " N-0001' > guard.sh"}
	r.hook(t, "tool-notes", "Bash", "dev", cmd)
	if err := os.WriteFile(filepath.Join(r.projDir, "guard.sh"), []byte(guardText("")), 0o644); err != nil {
		t.Fatal(err)
	}
	r.hook(t, "bind-work", "Bash", "dev", cmd)
	grep := map[string]string{"command": "git grep '" + lint.EnforceMarkWord + " N-0001'"} // reading it writes nothing
	r.hook(t, "tool-notes", "Bash", "reader", grep)
	r.hook(t, "bind-work", "Bash", "reader", grep)
	r.git(t, "add", "guard.sh")
	if _, err := r.record(t, "dev", true); err == nil {
		t.Error("the shell author recorded the check")
	}
	if out, err := r.record(t, "reader", true); err != nil || strings.Contains(out, "unknown") {
		t.Errorf("%v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(r.repoDir), "enforces-seen.ndjson")); err != nil {
		t.Fatal(err)
	}
	if out, err := r.record(t, "dev", true); err != nil || !strings.Contains(out, "author of the mark unknown") || r.check(t).MarkAuthor != store.MarkAuthorUnknown {
		t.Errorf("%v\n%s", err, out)
	}
	out, _ := execCerne(t, "show", "N-0001", "--dir", r.projDir)
	if !strings.Contains(out, "author of the mark unknown") {
		t.Errorf("show hides it:\n%s", out)
	}
}

// F-0754 crit. 19: the request has the rule, the check, how to run it and the
// task, and nothing of the card.
func TestNoteCheckRequest(t *testing.T) {
	r := newCheckRig(t)
	if out, err := execCerne(t, "feature", "new", "Guard the dist folder", "--context", "secret reason", "--dir", r.projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := execCerne(t, "note", "link", "N-0001", "--informs", "F-0001", "--dir", r.projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := execCerne(t, "note", "check", "N-0001", "--dir", r.projDir); err == nil || !strings.Contains(err.Error(), "no versioned file carries") {
		t.Errorf("no mark: %v", err)
	}
	r.write(t, "", "dist_test.go", "package x\n\n// "+lint.EnforceMarkWord+" N-0001\nfunc TestDist(t *testing.T) {}\n")
	out, err := execCerne(t, "note", "check", "n-0001", "--dir", r.projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Never commit ui/dist", "dist_test.go:3, fails before the push", "go test ./. -run '^TestDist$' -count=1", "delete it, skip it", "cerne note check N-0001 --record", `"file": "dist_test.go"`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	for _, leak := range []string{"F-0001", "Guard the dist", "secret reason"} {
		if strings.Contains(out, leak) {
			t.Errorf("the request carries %q", leak)
		}
	}
	bad := filepath.Join(t.TempDir(), "a.json")
	for _, text := range []string{`{"attempts":[]}`, `{"attempts":[{"tried":"x","command":"y","caught":true}]}`, `{"attempts":[{"tried":"x","command":"y","output":"z","cought":true}]}`, `{"file":"other.go","attempts":[{"tried":"x","command":"y","output":"z","caught":true}]}`} {
		if err := os.WriteFile(bad, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := execCerne(t, "note", "check", "N-0001", "--record", bad, "--dir", r.projDir); err == nil || strings.Contains(err.Error(), "version") {
			t.Errorf("%s was recorded:\n%s", text, out)
		}
	}
}

// F-0754 crit. 10, 11, 23: the list and the show say the file and when it runs,
// a decision included, and the complete which marks the delivery touched.
func TestMarkedChecksAreShown(t *testing.T) {
	r := newCheckRig(t)
	if out, err := execCerne(t, "decision", "new", "The CI writes dist", "--dir", r.projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	mark := "# " + lint.EnforceMarkWord
	r.write(t, "", "gone.sh", mark+" N-0001\n")
	r.write(t, "", "kept.sh", mark+" N-0001\n")
	r.write(t, "", "changed.sh", mark+" N-0001\n")
	r.git(t, "add", "-A")
	r.git(t, "commit", "-q", "-m", "base")
	r.git(t, "switch", "-q", "-c", "feat")
	r.git(t, "rm", "-q", "gone.sh")
	r.write(t, "", "changed.sh", mark+" N-0001\nexit 0\n")
	r.write(t, "", "ci.yml", mark+" N-0001, D-0001 (ci)\n")
	r.git(t, "commit", "-q", "-am", "delivery")

	out, err := execCerne(t, "note", "list", "--dir", r.projDir)
	if err != nil || !strings.Contains(out, "enforced by ci.yml:1 (CI only), not checked by another agent yet") || !strings.Contains(out, "enforced by kept.sh:1 (before the push)") {
		t.Errorf("list (%v):\n%s", err, out)
	}
	if out, err = execCerne(t, "show", "D-0001", "--dir", r.projDir); err != nil || !strings.Contains(out, "enforced by: ci.yml:1 (CI only)\n") {
		t.Errorf("decision (%v):\n%s", err, out)
	}
	if out, err = execCerne(t, "show", "N-0001", "--json", "--dir", r.projDir); err != nil || !strings.Contains(out, `"enforced_by"`) {
		t.Errorf("json (%v):\n%s", err, out)
	}
	ctx, err := resolveProject(r.projDir)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printCompleteEnforces(&buf, ctx)
	for _, want := range []string{"created N-0001 in ci.yml:1 (CI only)", "created D-0001 in ci.yml:1 (CI only)\n", "changed N-0001 in changed.sh:1", "removed N-0001 from gone.sh", "cerne note check N-0001"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("complete lacks %q:\n%s", want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "kept.sh") {
		t.Errorf("an untouched mark is listed:\n%s", buf.String())
	}
}
