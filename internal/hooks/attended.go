package hooks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// An Orca session (F-0813) has a person in its chat although Claude Code
// reports it unattended. Its variables are inherited by a claude -p opened
// there, so the process tree decides: only shells stand between cerne and the
// nearest claude, and orcaParent started it (Orca 1.4.328, Claude Code
// 2.1.358). Any doubt is unattended.

// orcaParent is the program Orca starts a session's claude from.
const orcaParent = "orca-provider-exec"

// shells are what may stand between cerne and its claude. A child Claude can go
// by another name (its version, node), so anything else ends the walk.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true}

// orcaSession reports a session cerne would call unattended that Orca attends.
// The variables are tested first, so no other session reads the process table.
func orcaSession() bool {
	return os.Getenv("CLAUDE_CODE_SESSION_ATTENDED") == "0" && os.Getenv("ORCA_STRUCTURED_SESSION") != "" && orcaTree()
}

// orcaWait bounds the walk: a hook never holds a session (N-0021).
var orcaWait = 2 * time.Second // var: a test reads the tree under load (B-0206)

// orcaTree walks the process tree once per process.
var orcaTree = sync.OnceValue(walkOrca)

func walkOrca() bool {
	ctx, cancel := context.WithTimeout(context.Background(), orcaWait)
	defer cancel()
	// One ps per level: asking the whole table for the names costs far more on macOS.
	return startedByOrca(func(pid int) (int, string) {
		out, err := exec.CommandContext(ctx, "ps", "-ww", "-o", "ppid=,comm=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			return 0, ""
		}
		return psLine(string(out))
	}, os.Getppid())
}

// psLine reads the parent and the program name of one line of ps.
func psLine(line string) (int, string) {
	f := strings.Fields(line)
	if len(f) < 2 {
		return 0, ""
	}
	ppid, _ := strconv.Atoi(f[0])
	return ppid, filepath.Base(strings.Join(f[1:], " ")) // a path may hold spaces
}

// startedByOrca walks up from pid, through shells, to the nearest claude and
// reports whether orcaParent started it. look gives a process's parent and program name, or
// zero values for one it cannot read.
func startedByOrca(look func(pid int) (int, string), pid int) bool {
	for range 32 { // deeper than any chain; it ends a loop
		if pid <= 1 {
			return false
		}
		ppid, name := look(pid)
		if name == "claude" {
			_, p := look(ppid)
			// Linux keeps the first 15 characters of a program's name.
			return p == orcaParent || runtime.GOOS == "linux" && p == orcaParent[:15]
		}
		if !shells[strings.TrimPrefix(name, "-")] { // a login shell is -zsh
			return false
		}
		pid = ppid
	}
	return false
}
