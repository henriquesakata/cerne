package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runSubagentScript runs the SubagentStart script with stub as the cerne on
// PATH, which appends its arguments and stdin to the returned log.
func runSubagentScript(t *testing.T, stub, payload string, env ...string) (out, calls string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	body := "#!/bin/sh\nprintf '%s|%s\\n' \"$*\" \"$(cat)\" >> '" + log + "'\n" + stub + "\n"
	if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "assets/cerne-subagent-context.sh")
	cmd.Env = append([]string{"PATH=" + dir + ":/usr/bin:/bin", "HOME=" + t.TempDir()}, env...)
	cmd.Stdin = strings.NewReader(payload)
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("script: %v", err)
	}
	logged, _ := os.ReadFile(log)
	return string(stdout), string(logged)
}

// F-0805 crit. 20: the script runs cerne once, with the payload on stdin, and
// prints its envelope as it is; F-0668 crit. 1: so the block is logged against
// its session.
func TestSubagentScriptRunsCerneOnce(t *testing.T) {
	payload := `{"session_id":"s-1","cwd":"/x"}`
	envelope := `{"hookSpecificOutput":{"additionalContext":"a\n%s \\ b"}}`
	out, calls := runSubagentScript(t, "printf '%s\\n' '"+envelope+"'", payload)
	if want := "hook subagent-context --format claude|" + payload + "\n"; calls != want {
		t.Errorf("cerne calls:\n%q\nwant\n%q", calls, want)
	}
	if out != envelope+"\n" {
		t.Errorf("output %q, want %q", out, envelope+"\n")
	}
}

// F-0805 crit. 20: a cerne that does not know the command, fails or has
// nothing to say leaves the hook empty and successful.
func TestSubagentScriptEmptyAndSuccessful(t *testing.T) {
	for name, stub := range map[string]string{
		"an unknown command answered with help": "echo 'Plumbing for the agent hooks'; echo 'Usage:'",
		"an unknown flag":                       "echo '{half'; exit 1",
		"nothing to say":                        "exit 0",
	} {
		if out, _ := runSubagentScript(t, stub, `{}`); out != "" {
			t.Errorf("%s: %q", name, out)
		}
	}
	if out, calls := runSubagentScript(t, "echo '{}'", `{}`, "CERNE_NO_AGENT_HOOKS=1"); out != "" || calls != "" {
		t.Errorf("turned off: output %q, calls %q", out, calls)
	}
}
