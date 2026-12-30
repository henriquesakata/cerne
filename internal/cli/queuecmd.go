package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// The write queue of F-0806 as the commands see it: 'work log', 'note
// feedback' and 'feature learnings --skip' answer once their request is stored,
// and a detached process writes it to the backend.

// waitHelp is the --wait flag of the writes the queue takes.
const waitHelp = "write to the backend before answering, as when the queue cannot be used"

// queueWrite answers a write the queue takes; done is false when it must be
// written on the spot: --wait, CI, a request the check refuses (today's path
// confirms the refusal, or writes) or one that could not be stored.
func queueWrite(cmd *cobra.Command, dir, what string, enqueue func(projCtx) (string, error)) (done bool, err error) {
	if wait, _ := cmd.Flags().GetBool("wait"); wait || os.Getenv("CI") != "" {
		return false, nil
	}
	ctx, err := resolvePaths(dir)
	if err != nil {
		return false, nil
	}
	code, err := enqueue(ctx)
	if err != nil {
		return false, nil
	}
	queueOpened = true
	if err := startQueue(ctx.projDir, ctx.repoDir); err != nil {
		// Already stored: the queue is applied, the request never written twice.
		if err := app.ApplyNow(ctx.repoDir, code); err != nil {
			return true, err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "written: %s (%s)\n", what, code)
		return true, nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "queued %s: %s ('cerne queue' lists what is not written yet)\n", code, what)
	return true, nil
}

func newQueueCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "queue",
		Short: "The writes not yet in the backend (work log, note feedback, learnings skip)",
		Args:  cobra.NoArgs,
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newQueueApplyCmd(&dir))
	return cmd
}

// newQueueApplyCmd is the queue's own process, started detached: errors go to
// stderr, which the spawn points at a log, and the exit is always 0.
func newQueueApplyCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:    "apply",
		Short:  "Queue plumbing: write what waits to the backend",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolvePaths(*dir)
			if err == nil {
				err = app.ApplyQueue(ctx.repoDir, time.Now())
			}
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), err)
			}
			return nil
		},
	}
}

// startQueue starts the queue's process and returns as soon as it started, as
// the session refresh is started (F-0575). A var so no test spawns it (B-0180).
var startQueue = func(projDir, repoDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.HasSuffix(strings.TrimSuffix(exe, ".exe"), ".test") {
		return nil // the test binary would re-run the suite
	}
	log, err := os.OpenFile(repoDir+".queue.log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	return queueProcess(exe, projDir, log).Start()
}

// queueProcess is the detached child that applies the queue.
func queueProcess(exe, projDir string, log *os.File) *exec.Cmd {
	return detached(exe, projDir, log, "queue", "apply", "--dir", projDir)
}

// queueOpened says this command already asked for the queue's process.
var queueOpened bool

// openQueue starts the queue's process after a call that finds requests
// waiting (F-0806 crit. 10). It prints nothing and never fails a call (N-0021);
// with an empty queue it costs one directory listing.
func openQueue(cmd *cobra.Command, args []string) {
	defer func() { _ = recover() }()
	opened := queueOpened
	queueOpened = false
	if opened || cmd == nil || strings.HasSuffix(cmd.CommandPath(), " queue apply") {
		return
	}
	cacheDir := callCacheDir(cmd, args)
	if cacheDir == "" {
		return
	}
	repoDir := filepath.Join(cacheDir, "repo")
	if !app.QueueDue(repoDir, time.Now()) {
		return
	}
	start, ok := dirArg(cmd, args)
	if !ok {
		start = "."
	}
	if _, projDir, err := project.LoadConfig(start); err == nil {
		_ = startQueue(projDir, repoDir)
	}
}
