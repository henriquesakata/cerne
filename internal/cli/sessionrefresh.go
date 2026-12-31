package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/project"
)

// newHookRefreshCloneCmd is what a session start runs detached (F-0575): the
// read refresh of every command (SafePull, with its 60 s window) and the index
// catch-up, so a teammate's push reaches this machine's note hooks by the first
// prompt. It writes only to the cache — clone and index — never to the
// project checkout. Errors go to stderr, which the spawn points at a log, and
// the exit is always 0: nobody waits on it.
func newHookRefreshCloneCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:    "refresh-clone",
		Short:  "Hook plumbing: refresh the shared clone and catch the search index up (F-0575)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := resolveProject(dir); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (default: current)")
	return cmd
}

// sessionRefreshLogPath is the refresh's log, beside the clone like the compile
// log; each spawn truncates it, so it holds the last refresh only.
func sessionRefreshLogPath(repoDir string) string { return repoDir + ".refresh.log" }

func sessionRefreshCmd(exe, projDir string, log *os.File) *exec.Cmd {
	return detached(exe, projDir, log, "hook", "refresh-clone", "--dir", projDir)
}

// detached is a background child: no stdin, and stdout and stderr in log, never
// the caller's own pipes, so whoever reads the caller's output is not held open
// by the child (F-0575 crit. 1).
func detached(exe, projDir string, log *os.File, args ...string) *exec.Cmd {
	c := exec.Command(exe, args...)
	c.Dir = projDir
	c.Stdin = nil // /dev/null
	c.Stdout = log
	c.Stderr = log
	c.Env = project.Backgrounded(os.Environ())
	return c
}

// sessionRefreshExe is the binary the refresh re-runs: this one. A var so a
// test can point the real spawn at a slow child.
var sessionRefreshExe = os.Executable

// startSessionRefresh spawns the refresh and returns as soon as it started: it
// is never Wait()ed, so it outlives the hook, reparented to init, as the
// background compile does (compilebg.go). A var so tests record the spawn.
var startSessionRefresh = func(projDir, repoDir string) error {
	exe, err := sessionRefreshExe()
	if err != nil {
		return err
	}
	// Under `go test` the executable is the test binary, which would re-run
	// the suite instead of the hook (see startBackgroundCompile).
	if strings.HasSuffix(strings.TrimSuffix(exe, ".exe"), ".test") {
		return nil
	}
	log, err := os.OpenFile(sessionRefreshLogPath(repoDir), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	return sessionRefreshCmd(exe, projDir, log).Start()
}

// fireSessionRefresh is the session start's call (F-0575), from both
// session-start points, after cloneIsOurs. Fail-open (N-0021): whatever goes
// wrong, the session starts as it would have.
func fireSessionRefresh(projectID, projDir string) {
	cacheDir, err := project.CacheDir(projectID)
	if err != nil {
		return
	}
	_ = startSessionRefresh(projDir, filepath.Join(cacheDir, "repo"))
}
