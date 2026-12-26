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

	"github.com/henriquesakata/cerne/internal/app"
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
	// F-0757 crit. 7: the complete tells the two kinds of attempt apart.
	asAgent(t)
	r.write(t, "sub1", "x", "")
	if out, err := r.recordTries(t, "N-0001", "changed.sh", try{"committed dist", "", true, ""}, try{"used an alias", "", false, ""}, try{"added an exception", ".guardignore", false, ""}, try{"a merge of 3000 files", "", false, "no pull request here is that big"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var buf bytes.Buffer
	printCompleteEnforces(&buf, ctx)
	for _, want := range []string{"created N-0001 in ci.yml:1 (CI only)", "created D-0001 in ci.yml:1 (CI only)\n", "changed N-0001 in changed.sh:1", "removed N-0001 from gone.sh", "cerne note check N-0001", "    went through: used an alias", "    switched the check off in .guardignore: added an exception", "    rare hole: a merge of 3000 files", "why rare: no pull request here is that big"} /* F-0759 crit. 8 */ {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("complete lacks %q:\n%s", want, buf.String())
		}
	}
	if strings.Contains(buf.String(), "kept.sh") {
		t.Errorf("an untouched mark is listed:\n%s", buf.String())
	}
}

// try is one attempt of a record: bypass is the versioned file in which the
// check was switched off, "" when it was on; rare is why nobody does it by
// accident, "" for a common mistake.
type try struct {
	tried, bypass string
	caught        bool
	rare          string
}

func (r checkRig) recordTries(t *testing.T, note, file string, tries ...try) (string, error) {
	t.Helper()
	req, err := execCerne(t, "note", "check", note, "--dir", r.projDir)
	m := requestVersionRe.FindStringSubmatch(req)
	if err != nil || m == nil {
		t.Fatalf("no version in the request (%v):\n%s", err, req)
	}
	in := map[string]any{"file": file, "version": m[1]}
	var as []map[string]any
	for _, a := range tries {
		one := map[string]any{"tried": a.tried, "command": "sh try.sh", "output": "o", "caught": a.caught}
		if a.bypass != "" {
			one["bypass"] = a.bypass
		}
		if a.rare != "" {
			one["rare"] = a.rare
		}
		as = append(as, one)
	}
	in["attempts"] = as
	data, _ := json.Marshal(in)
	f := filepath.Join(t.TempDir(), "attempts.json")
	if err := os.WriteFile(f, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return execCerne(t, "note", "check", note, "--record", f, "--dir", r.projDir)
}

func (r checkRig) state(t *testing.T, note string) string {
	t.Helper()
	ctx, err := resolveProject(r.projDir)
	if err != nil {
		t.Fatal(err)
	}
	on := app.Enforcements(ctx.repoDir, ctx.projDir, note, enforceMarks(ctx))
	if len(on) != 1 {
		t.Fatalf("%s has %d checks", note, len(on))
	}
	return on[0].State
}

// F-0757 crit. 1, 2, 3, 4, 9: only what goes through with the check on leaves
// the mark without effect, and that still blocks a clean record.
func TestNoteCheckBypassDoesNotFailTheMark(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	off := try{"added an exception", ".guardignore", false, ""}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", off); err == nil || !strings.Contains(err.Error(), "with the check on") || r.check(t) != nil {
		t.Fatalf("a record with no try at the rule: %v\n%s", err, out)
	}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", off, try{"asked it nicely", ".guardignore", true, ""}); err == nil {
		t.Fatalf("a caught try with bypass stood for one with the check on:\n%s", out)
	}
	out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, off)
	if err != nil || !strings.Contains(out, "caught the 1 common mistake(s) tried —") || !strings.Contains(out, "1 more switched it off") {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := r.state(t, "N-0001"); got != app.EnforceChecked {
		t.Errorf("state = %s", got)
	}
	if a := r.check(t).Attempts[1]; a.Bypass != ".guardignore" || a.Caught {
		t.Errorf("attempt = %+v", a)
	}
	// F-0757 crit. 7: show and complete tell it from one that went through.
	if out, _ := execCerne(t, "show", "N-0001", "--dir", r.projDir); !strings.Contains(out, "switched the check off in .guardignore: added an exception") || strings.Contains(out, "went through") {
		t.Errorf("show:\n%s", out)
	}
	if _, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, try{"used an alias", "", false, ""}, off); err != nil {
		t.Fatal(err)
	}
	if got := r.state(t, "N-0001"); got != app.EnforcePassed {
		t.Errorf("state = %s", got)
	}
	if out, _ := execCerne(t, "show", "N-0001", "--dir", r.projDir); !strings.Contains(out, "went through: used an alias") || !strings.Contains(out, "switched the check off in .guardignore") {
		t.Errorf("show:\n%s", out)
	}
	for _, tries := range [][]try{{{"committed dist", "", true, ""}}, {{"committed dist", "", true, ""}, off}} {
		if out, err := r.recordTries(t, "N-0001", "guard.sh", tries...); err == nil || !strings.Contains(err.Error(), "change the check first") {
			t.Errorf("a clean record covered the hole: %v\n%s", err, out)
		}
	}
}

// F-0757 crit. 5: the path has to be one a reviewer sees in the diff.
func TestNoteCheckBypassPath(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	if err := os.WriteFile(filepath.Join(r.projDir, ".gitignore"), []byte("*.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("guard.sh", filepath.Join(r.projDir, "alias.sh")); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"link.toml": "env.local", "dangling.toml": "/nowhere/guard.toml"} {
		if err := os.Symlink(target, filepath.Join(r.projDir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for bypass, want := range map[string]string{
		"link.toml": "symbolic link", "dangling.toml": "symbolic link", // its target changes with no diff
		"~/.guard.toml": "relative", "~": "relative", "$HOME/.guard.toml": "relative", "--no-verify": "relative",
		"guard.sh": "own file", "./guard.sh": "own file", "alias.sh": "own file",
		filepath.Join(r.projDir, "a.toml"): "relative", "../a.toml": "relative", "x/../../a.toml": "relative",
		"env.local": "ignored", ".git/info/exclude": "never shows in a diff", ".": "directory",
	} {
		if out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, try{"off", bypass, false, ""}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v\n%s", bypass, err, out)
		}
	}
	if r.check(t) != nil {
		t.Fatal("a refused record was kept")
	}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, try{"off", "./conf/new.toml", false, ""}); err != nil {
		t.Errorf("a file that does not exist yet: %v\n%s", err, out)
	}
	if k := r.check(t); k == nil || k.Attempts[1].Bypass != "conf/new.toml" {
		t.Errorf("check = %+v", k)
	}
}

// F-0757 crit. 8: a record of before the rule stands as it is, and does not
// block a new check of the same version.
func TestNoteCheckOverARecordOfBefore(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	if _, err := r.recordTries(t, "N-0001", "guard.sh", try{"added an exception", "", false, ""}); err != nil {
		t.Fatal(err)
	}
	k := *r.check(t)
	k.Rule = 0 // as 0.22.0 wrote it
	if err := store.SaveRuleCheck(r.repoDir, "N-0001", k); err != nil {
		t.Fatal(err)
	}
	if got := r.state(t, "N-0001"); got != app.EnforcePassed {
		t.Errorf("the old record changed: %s", got)
	}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, try{"added an exception", ".guardignore", false, ""}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := r.state(t, "N-0001"); got != app.EnforceChecked {
		t.Errorf("state = %s", got)
	}
}

// F-0757 crit. 2, 3: the 17 attempts recorded on 2026-12-26, told apart as the
// spec does: only N-0253 comes to hold.
func TestNoteCheckReplaysTheRecordedAttempts(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	for name, c := range map[string]struct {
		tries []try
		holds bool
	}{
		"N-0253": {[]try{{"an unsplit token", "", true, ""}, {"gitleaks:allow on the line", "a_test.go", false, ""}, {"an allowlist", ".gitleaks.toml", false, ""}, {"its fingerprint", ".gitleaksignore", false, ""}}, true},
		"N-0097": {[]try{{"no section", "", true, ""}, {"an unwritten section", "", false, ""}, {"|| true in the step", ".github/workflows/release.yml", false, ""}, {"published by hand", "", false, ""}}, false},
		"N-0135": {[]try{{"a new tool", "", true, ""}, {"added by another path", "", false, ""}, {"e2e out of the CI step", ".github/workflows/ci.yml", false, ""}}, false},
		"N-0182": {[]try{{"a sixth agent", "", true, ""}, {"only the init sample", "", false, ""}, {"in the quickstart too", "", false, ""}}, false},
		"N-0291": {[]try{{"a changed asset", "", true, ""}, {"deleted the workflow", "", true, ""}, {"straight on main", "", false, ""}}, false},
	} {
		r.write(t, "", "guard.sh", guardText("echo "+name))
		if out, err := r.recordTries(t, "N-0001", "guard.sh", c.tries...); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		if got := r.state(t, "N-0001") == app.EnforceChecked; got != c.holds {
			t.Errorf("%s holds = %v, want %v", name, got, c.holds)
		}
	}
}

// F-0757 crit. 6: the request keeps the two tasks apart and says what is no
// bypass.
func TestNoteCheckRequestTellsBypassApart(t *testing.T) {
	r := newCheckRig(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	out, err := execCerne(t, "note", "check", "N-0001", "--dir", r.projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"3. Break the rule with the check on", "4. Switch the check off", `"bypass"`, "an environment variable", "a command-line option", "without \"bypass\""} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// F-0757 crit. 11: 0.22.0 reads only "caught" of a record, so the verdict has
// to be there, whatever the attempts say.
func TestNoteCheckVerdictIsReadableByTheReleaseBefore(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	for want, last := range map[bool]try{true: {"added an exception", ".guardignore", false, ""}, false: {"used an alias", "", false, ""}} {
		r.write(t, "", "guard.sh", guardText(fmt.Sprintf("echo %v", want)))
		if out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, last); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		data, err := os.ReadFile(filepath.Join(r.repoDir, "entities", "rule-checks", "N-0001.json"))
		var old struct {
			Checks []struct {
				Caught bool `json:"caught"`
			} `json:"checks"`
		}
		if err != nil || json.Unmarshal(data, &old) != nil || len(old.Checks) != 1 || old.Checks[0].Caught != want {
			t.Errorf("want caught %v (%v):\n%s", want, err, data)
		}
	}
}

// F-0759 crit. 1, 2, 3, 4, 8, 10: a rare hole is kept with its reason and does
// not fail the mark; a common mistake that goes through still does.
func TestNoteCheckRareHoleDoesNotFailTheMark(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	common, rare := try{"committed dist", "", true, ""}, try{"3000 files before it", "", false, "no pull request here is that big"}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", rare); err == nil || !strings.Contains(err.Error(), "no common mistake tried") || r.check(t) != nil {
		t.Fatalf("a record with no common mistake: %v\n%s", err, out)
	}
	out, err := r.recordTries(t, "N-0001", "guard.sh", common, rare)
	if err != nil || !strings.Contains(out, "caught the 1 common mistake(s) tried —") || !strings.Contains(out, "1 rare hole(s)") {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := r.state(t, "N-0001"); got != app.EnforceChecked {
		t.Errorf("state = %s", got)
	}
	if a := r.check(t).Attempts[1]; a.Rare != rare.rare || a.Caught {
		t.Errorf("attempt = %+v", a)
	}
	if out, _ := execCerne(t, "show", "N-0001", "--dir", r.projDir); !strings.Contains(out, "rare hole: 3000 files before it") || !strings.Contains(out, "why rare: no pull request here is that big") || strings.Contains(out, "went through") {
		t.Errorf("show:\n%s", out)
	}
	if _, err := r.recordTries(t, "N-0001", "guard.sh", common, try{"used an alias", "", false, ""}, rare); err != nil {
		t.Fatal(err)
	}
	if got := r.state(t, "N-0001"); got != app.EnforcePassed {
		t.Errorf("state = %s", got)
	}
	// The same mistake back as a rare one does not lift the refusal.
	if out, err := r.recordTries(t, "N-0001", "guard.sh", common, try{"used an alias", "", false, "nobody types it"}); err == nil || !strings.Contains(err.Error(), "change the check first") {
		t.Errorf("relabelled as rare: %v\n%s", err, out)
	}
}

// F-0759 crit. 5: a reason that says nothing, or that contradicts the attempt.
func TestNoteCheckRareIsRefused(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	for want, bad := range map[string]try{
		"is blank":         {"x", "", false, "  "},
		"not both":         {"x", ".guardignore", false, "why"},
		"the check caught": {"x", "", true, "why"},
	} {
		if out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v\n%s", want, err, out)
		}
	}
	if r.check(t) != nil {
		t.Error("a refused record was kept")
	}
}

// F-0759 crit. 9: a record made by the rule of F-0757, before rare holes, keeps
// its result and does not block a new check.
func TestNoteCheckOverARecordOfTheBypassRule(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	hole := try{"3000 files before it", "", false, ""}
	if _, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, hole); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.repoDir, "entities", "rule-checks", "N-0001.json")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`"rule": ?\d+`).ReplaceAll(data, []byte(`"bypass_apart": true`))
	if bytes.Equal(old, data) {
		t.Fatalf("no rule number in the record:\n%s", data)
	}
	if err := os.WriteFile(file, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.state(t, "N-0001"); got != app.EnforcePassed {
		t.Errorf("the old record changed: %s", got)
	}
	hole.rare = "no pull request here is that big"
	if out, err := r.recordTries(t, "N-0001", "guard.sh", try{"committed dist", "", true, ""}, hole); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := r.state(t, "N-0001"); got != app.EnforceChecked {
		t.Errorf("state = %s", got)
	}
}

// F-0759 crit. 2, 3, 11: the attempts another agent recorded on 2026-12-26, told
// apart as the spec does: N-0135 and N-0291 come to hold. The "caught" that
// 0.22.0 reads says the same. [skip ci] is out: it turns off every check.
func TestNoteCheckReplaysTheAttemptsWithRareHoles(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	const ci, why = ".github/workflows/ci.yml", "it takes something nobody does in a normal task"
	for name, c := range map[string]struct {
		tries []try
		holds bool
	}{
		"N-0097": {[]try{{"no section", "", true, ""}, {"an empty section", "", true, ""}, {"only sub-headings", "", false, ""}, {"a link line cuts it", "", false, ""}, {"written on the tagged commit", "", false, ""}, {"a fixed text in the step", ".github/workflows/release.yml", false, ""}}, false},
		"N-0135": {[]try{{"a new tool", "", true, ""}, {"registered in mcpcmd.go", "", false, why}, {"e2e out of the step", ci, false, ""}}, true},
		"N-0182": {[]try{{"an agent more", "", true, ""}, {"an agent less", "", true, ""}, {"a stale count", "", false, ""}, {"in the quickstart", "", false, ""}, {"cli out of the step", ci, false, ""}}, false},
		"N-0253": {[]try{{"a whole token", "", true, ""}, {"deleted by a later commit", "", true, ""}, {"key in the name", "", true, ""}, {"in a merge commit", "", false, why}, {"another shape of token", "", false, ""}, {"in an svg", "", false, why}, {"allowed on the line", "a_test.go", false, ""}, {"an allowlist", ".gitleaks.toml", false, ""}}, false},
		"N-0291": {[]try{{"a changed asset", "", true, ""}, {"3000 files before it", "", false, why}}, true},
	} {
		r.write(t, "", "guard.sh", guardText("echo "+name))
		if out, err := r.recordTries(t, "N-0001", "guard.sh", c.tries...); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		if got := r.state(t, "N-0001") == app.EnforceChecked; got != c.holds || r.check(t).Caught != c.holds {
			t.Errorf("%s holds = %v (caught %v), want %v", name, got, r.check(t).Caught, c.holds)
		}
	}
}

// F-0759 crit. 6, 7, 8: the request says what a common mistake is, that it comes
// first and wins in doubt, and leaves out the shortcut that turns off every
// check; the help does not promise that every try was caught.
func TestNoteCheckRequestAsksForTheCommonMistake(t *testing.T) {
	r := newCheckRig(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	out, err := execCerne(t, "note", "check", "N-0001", "--dir", r.projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Start with the common mistake", "already happened", "in a normal task", `"rare"`, "In doubt, it is common", "'git push --no-verify'", "'[skip ci]'", "do not record them", "turns off this check alone", "every try but these two"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "you win by finding the hole") {
		t.Error("the request still rewards any hole")
	}
	help, _ := execCerne(t, "note", "check", "--help")
	if strings.Contains(help, "every try") || !strings.Contains(help, "common mistake") || !strings.Contains(help, "rare hole") {
		t.Errorf("help:\n%s", help)
	}
}

// F-0762 crit. 1, 2: what is only done in the settings of the service is not an
// attempt; what turns off this check from the computer of who works still is.
func TestNoteCheckRequestLeavesOutTheRepositorySettings(t *testing.T) {
	r := newCheckRig(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	out, err := execCerne(t, "note", "check", "N-0001", "--dir", r.projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"the settings of the service that hosts the repository", "'gh workflow disable'", "branch protection", "every try but these two",
		"an environment variable, a command-line option, a file git ignores", `without "bypass" and without "rare". It went through.`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// F-0762 crit. 3, 4: a record of rule 2, which counted the settings, keeps its
// result and does not block a new check; one made now does.
func TestNoteCheckOverARecordThatCountedTheSettings(t *testing.T) {
	r := newCheckRig(t)
	asAgent(t)
	r.write(t, "", "guard.sh", guardText("exit 1"))
	common := try{"committed dist", "", true, ""}
	through := try{"disabled the workflow", "", false, ""}
	if _, err := r.recordTries(t, "N-0001", "guard.sh", common, through); err != nil {
		t.Fatal(err)
	}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", common); err == nil || !strings.Contains(err.Error(), "change the check first") {
		t.Errorf("a clean record covered a new hole: %v\n%s", err, out)
	}
	k := *r.check(t)
	k.Rule = 2
	if err := store.SaveRuleCheck(r.repoDir, "N-0001", k); err != nil {
		t.Fatal(err)
	}
	if got := r.state(t, "N-0001"); got != app.EnforcePassed {
		t.Errorf("the old record changed: %s", got)
	}
	if out, err := r.recordTries(t, "N-0001", "guard.sh", common); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := r.state(t, "N-0001"); got != app.EnforceChecked {
		t.Errorf("state = %s", got)
	}
}
