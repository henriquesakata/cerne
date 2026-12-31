package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
)

// `work start --earlier-turns` reaches the ledger through the bind hook, which
// reads it from the command the agent ran: never from a title that only quotes
// it, and never from a subagent, whose work owns its own turns only.
func TestEarlierTurnsBind(t *testing.T) { // B-0191
	projDir, _, repoDir := setupProject(t)
	stdout := stdoutOf(t, "work", "start", "Register the earlier task", "--earlier-turns", "--dir", projDir)
	for _, c := range []struct {
		sess, agent, command string
		want                 bool
	}{
		{"asked", "", `cerne work start "Register the earlier task" --earlier-turns`, true},
		{"before", "", `cerne work start --earlier-turns "Register the earlier task"`, true},
		{"continued", "", "cerne work start \"Register the earlier task\" \\\n  --earlier-turns", true},
		{"plain", "", `cerne work start "Register the earlier task"`, false},
		{"quoted", "", `cerne work start "Explain the --earlier-turns flag"`, false},
		{"sub", "a0dev", `cerne work start "Register the earlier task" --earlier-turns`, false},
		{"off", "", `cerne work start "Register the earlier task" --earlier-turns=false`, false},
		{"one", "", `cerne work start "Register the earlier task" --earlier-turns=1`, true},
		{"upper", "", `cerne work start "Register the earlier task" --earlier-turns=TRUE`, true},
		{"quotedflag", "", `cerne work start "Register the earlier task" "--earlier-turns"`, true},
		{"redirected", "", `cerne work start "Register the earlier task" --earlier-turns>out.txt`, true},
		{"chained", "", `cd . && cerne work start "Register the earlier task" --earlier-turns 2>&1 | tail -3`, true},
		{"zero", "", `cerne work start "Register the earlier task" --earlier-turns=0`, false},
		{"escaped", "", `cerne work start "Explain \" --earlier-turns \" here"`, false},
		{"comment", "", `cerne work start "Register the earlier task" # --earlier-turns`, false},
	} {
		stdin := hookJSON(t, c.sess, projDir, "Bash", map[string]any{"command": c.command}, map[string]any{"stdout": stdout})
		if c.agent != "" {
			stdin = withAgent(stdin, c.agent)
		}
		if out, err := execCerneStdin(t, stdin, "hook", "bind-work"); err != nil {
			t.Fatalf("%s: bind-work: %v\n%s", c.sess, err, out)
		}
		binds, err := cost.ReadBinds(filepath.Dir(repoDir))
		if err != nil || len(binds) == 0 || binds[len(binds)-1].Session != c.sess {
			t.Fatalf("%s: no bind recorded: %+v, %v", c.sess, binds, err)
		}
		if got := binds[len(binds)-1].Earlier; got != c.want {
			t.Errorf("%s: Earlier = %v, want %v", c.sess, got, c.want)
		}
	}
}

// The reminder comes once per session: it has to say, then, how a work opened in
// a later turn still counts this one.
func TestStopWorkReminderNamesEarlierTurns(t *testing.T) { // B-0191
	projDir, _, _ := setupProject(t)
	transcript := stopTranscript(t, readCalls(maxLookupCalls+1), nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "s-late", projDir, transcript), "hook", "stop-check")
	if err != nil || !strings.Contains(out, "has no work open") ||
		!strings.Contains(out, "Opened in a later turn, add `--earlier-turns`: it then also takes every earlier turn of this session that no card or work owns.") {
		t.Fatalf("stop-check = %v\n%s", err, out)
	}
}

// A session another project counts gets no earlier turns, so the reminder does
// not offer them there.
func TestStopWorkReminderAcrossProjects(t *testing.T) { // B-0191
	projDir, _, repoDir := setupProject(t)
	other := filepath.Join(filepath.Dir(filepath.Dir(repoDir)), "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cost.AppendBind(other, cost.Bind{Session: "s-two", Entity: "W-0001", Harness: cost.HarnessClaudeCode, TS: time.Now()}); err != nil {
		t.Fatal(err)
	}
	transcript := stopTranscript(t, readCalls(maxLookupCalls+1), nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "s-two", projDir, transcript), "hook", "stop-check")
	if err != nil || !strings.Contains(out, "has no work open") || strings.Contains(out, "--earlier-turns") {
		t.Fatalf("stop-check = %v\n%s", err, out)
	}
}
