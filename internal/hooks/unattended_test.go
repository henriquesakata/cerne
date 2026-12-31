package hooks

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain drops the harness's marker of an unattended session: these tests
// run under agents, claude -p included.
func TestMain(m *testing.M) {
	os.Unsetenv("CLAUDE_CODE_SESSION_ATTENDED")
	os.Unsetenv("ORCA_STRUCTURED_SESSION")       // F-0813: nor an Orca session's, which would read as attended
	os.Exit(m.Run())
}

func gatesLine(t *testing.T, text string) string {
	t.Helper()
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(ln, "- HUMAN GATES") {
			return ln
		}
	}
	t.Fatalf("no HUMAN GATES line:\n%s", text)
	return ""
}

// B-0162: a claude -p process only exits when its background commands do, so
// the session rules of an unattended session must not teach the wait.
func TestSessionRulesUnattended(t *testing.T) {
	const stop = "no person attends this session: leave no cerne feature wait running (its process would not end), just stop."
	const wait = "leave `cerne feature wait F-… --for approved`"
	for _, v := range []string{"", "1"} {
		t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", v)
		if ln := gatesLine(t, SessionRules(true, "", false)); !strings.Contains(ln, wait) || strings.Contains(ln, stop) {
			t.Errorf("ATTENDED=%q: %s", v, ln)
		}
	}
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "0")
	want := gatesLine(t, SessionRules(true, "", false))
	if !strings.HasSuffix(want, stop) || strings.Contains(want, wait) {
		t.Errorf("unattended: %s", want)
	}
	// the installed script carries the same line, with or without cerne
	cmd := exec.Command("bash", reminderScript(t))
	cmd.Env = []string{"PATH=" + t.TempDir() + ":/usr/bin:/bin", "HOME=" + t.TempDir(), "CLAUDE_CODE_SESSION_ATTENDED=0"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := gatesLine(t, string(out))
	// the script's line differs from Go's before the tail: compare the tail
	if !strings.HasSuffix(got, stop) || strings.Contains(got, wait) {
		t.Errorf("script: %s", got)
	}
}
