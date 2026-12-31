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
// there, so the process tree decides: the parent of the nearest claude is
// orcaParent (Orca 1.4.328, Claude Code 2.1.358). Any doubt is unattended.

// orcaParent is the program Orca starts a session's claude from.
const orcaParent = "orca-provider-exec"

// orcaSession reports a session cerne would call unattended that Orca attends.
// The variables are tested first, so no other session reads the process table.
func orcaSession() bool {
	return os.Getenv("CLAUDE_CODE_SESSION_ATTENDED") == "0" && os.Getenv("ORCA_STRUCTURED_SESSION") != "" && orcaTree()
}

// orcaTree reads the process table once per process.
var orcaTree = sync.OnceValue(func() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-ww", "-o", "pid=,ppid=,comm=").Output()
	return err == nil && startedByOrca(string(out), os.Getppid())
})

// startedByOrca walks table, the lines of ps, up from pid to the nearest
// claude and reports whether orcaParent started it.
func startedByOrca(table string, pid int) bool {
	parent, name := map[int]int{}, map[int]string{}
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		id, _ := strconv.Atoi(f[0])
		parent[id], _ = strconv.Atoi(f[1])
		name[id] = filepath.Base(strings.Join(f[2:], " ")) // a path may hold spaces
	}
	for range len(parent) {
		if name[pid] == "claude" {
			p := name[parent[pid]]
			// Linux keeps the first 15 characters of a program's name.
			return p == orcaParent || runtime.GOOS == "linux" && p == orcaParent[:15]
		}
		pid = parent[pid]
	}
	return false
}
