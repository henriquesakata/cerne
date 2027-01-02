package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// F-0813 crit. 1, 2, 3: only the parent of the nearest claude tells an Orca
// session, and a chain cerne cannot read to the end does not count.
func TestStartedByOrca(t *testing.T) {
	// pid, then the line ps prints for it: its parent and its program.
	const orca = "10     1 /Applications/Orca Agents.app/Contents/MacOS/Orca Agents\n" +
		"  20    10 /Applications/Orca.app/Contents/Resources/orca-provider-exec\n" +
		"  30    20 claude\n" +
		"  40    30 /bin/zsh\n"
	type row struct {
		table string
		pid   int
		want  bool
	}
	rows := map[string]row{
		"from a tool shell":          {orca, 40, true},
		"a hook, a login shell":      {orca + "  50    40 sh\n  60    50 bash\n  70 60 -zsh\n  80 70 dash\n  90 80 ksh\n  95 90 fish\n", 95, true},
		"claude -p under a shell":    {orca + "  50    40 claude\n  60    50 bash\n", 60, false},
		"no claude":                  {orca, 20, false},
		"claude's parent not listed": {"  30    20 claude\n", 30, false},
		"a parent loop":              {"  30    31 bash\n  31    30 bash\n", 30, false},
		"nothing read":               {"", 40, false},
		"linux cuts names at 15":     {"  20 1 orca-provider-e\n  30 20 claude\n", 30, runtime.GOOS == "linux"},
	}
	// A child Claude may go by any name: only shells lead to the nearest one.
	for _, child := range []string{"2.1.358", "claude.exe", "node", "codex", "env"} {
		rows["under "+child] = row{orca + "  50    40 " + child + "\n  60    50 bash\n", 60, false}
	}
	for name, tc := range rows {
		procs := map[string]string{}
		for _, line := range strings.Split(tc.table, "\n") {
			pid, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
			procs[pid] = rest
		}
		look := func(pid int) (int, string) { return psLine(procs[strconv.Itoa(pid)]) }
		if got := startedByOrca(look, tc.pid); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// F-0813 crit. 4: in an Orca session the script takes cerne's answer, and with
// an older cerne or a failure it keeps the unattended text.
func TestReminder_OrcaWithoutAnAnswerStaysUnattended(t *testing.T) {
	for name, answer := range map[string]string{
		"older binary": "echo 'Usage: cerne hook [command]'; exit 0",
		"failure":      "echo 'cerne project rules half'; exit 1",
	} {
		dir := t.TempDir()
		stub := "#!/bin/sh\nif [ \"$2\" = wait-rules ]; then " + answer + "; fi\nexit 0\n"
		if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", reminderScript(t))
		cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "HOME=" + t.TempDir(),
			"CLAUDE_CODE_SESSION_ATTENDED=0", "ORCA_STRUCTURED_SESSION=1"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "leave no cerne feature wait running") || strings.Contains(string(out), "Usage:") {
			t.Errorf("%s:\n%.1500s", name, out)
		}
	}
}

// F-0813 crit. 2: an unattended session loses the wait however the script at
// hand words it, as the script's own sed does.
func TestWaitRules_UnattendedCutsAChangedSentence(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "0")
	const rules = "cerne project rules:\n- HUMAN GATES: ask. To be woken when the human acts: leave it running in the background, then stop.\n- NEXT\n"
	const want = "cerne project rules:\n- HUMAN GATES: ask. At a human gate " + NoWait + ".\n- NEXT\n"
	if got := WaitRules(rules); got != want {
		t.Errorf("got:\n%s", got)
	}
}

// B-0206, F-0813 crit. 1: read from the process tree, an Orca session is told
// to give the wait the longest Bash timeout, and no other session is. A
// stand-in ps answers the walk, and the deadline is wide: this reads what is
// said, never how fast the machine is.
func TestInBackgroundInAnOrcaSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no ps: always unattended on Windows")
	}
	fake := t.TempDir()
	const ps = "#!/bin/sh\nfor a; do last=$a; done\nif [ \"$last\" = 424242 ]; then echo '1 orca-provider-exec'; else echo '424242 claude'; fi\n"
	if err := os.WriteFile(filepath.Join(fake, "ps"), []byte(ps), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "0")
	wait, tree := orcaWait, orcaTree
	orcaWait, orcaTree = time.Minute, sync.OnceValue(walkOrca)
	t.Cleanup(func() { orcaWait, orcaTree = wait, tree })

	// internal/cli's session start size test adds this line by hand.
	t.Setenv("ORCA_STRUCTURED_SESSION", "1")
	if got, want := InBackground(), "running in the background with the longest Bash `timeout`"; got != want {
		t.Errorf("Orca session: %q, want %q", got, want)
	}
	t.Setenv("ORCA_STRUCTURED_SESSION", "")
	if got, want := InBackground(), "running in the background"; got != want {
		t.Errorf("not an Orca session: %q, want %q", got, want)
	}
}
