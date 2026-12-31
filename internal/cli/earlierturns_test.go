package cli

import (
	"path/filepath"
	"testing"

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
