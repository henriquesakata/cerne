package cli

import (
	"errors"
	"fmt"
	"io"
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
// confirms the refusal, or writes) or one that could not be stored. A check's
// refusal comes back with it, for refusedOr. With --wait or CI, a repeat of a
// request that waits (waiting gives its code) applies that one.
func queueWrite(cmd *cobra.Command, dir, what string, waiting func(projCtx) string, enqueue func(projCtx) (string, error)) (done bool, err error) {
	if wait, _ := cmd.Flags().GetBool("wait"); wait || os.Getenv("CI") != "" {
		return writeRepeat(cmd, dir, what, waiting)
	}
	ctx, err := resolvePaths(dir)
	if err != nil {
		return false, nil
	}
	code, err := enqueue(ctx)
	if errors.Is(err, app.ErrSkipQueued) {
		return true, err // the queue itself confirms this one
	}
	if app.IsCheckRefusal(err) {
		return false, err
	}
	if err != nil {
		return false, nil
	}
	queueOpened = true
	if err := startQueue(ctx.projDir, ctx.repoDir); err != nil {
		// Already stored: the queue is applied, the request never written twice.
		if err := app.ApplyNow(ctx.repoDir, code); errors.Is(err, app.ErrStillQueued) {
			fmt.Fprintf(cmd.OutOrStdout(), "queued %s: %s: %v\n", code, what, err)
			return true, nil
		} else if err != nil {
			return true, err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "written: %s (%s)\n", what, code)
		return true, nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "queued %s: %s ('cerne queue' lists what is not written yet)\n", code, what)
	return true, nil
}

// writeRepeat applies the waiting request this write on the spot repeats, so
// that it is not written twice; done is false with none.
func writeRepeat(cmd *cobra.Command, dir, what string, waiting func(projCtx) string) (done bool, err error) {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return false, nil
	}
	code := waiting(ctx)
	if code == "" {
		return false, nil
	}
	if err := app.ApplyRepeat(ctx.repoDir, code); err != nil {
		return true, err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "written: %s (%s)\n", what, code)
	return true, nil
}

// refusedOr is what a write on the spot answers: err, or, when err only says
// that the queue holds it, the refusal the check gave. Nobody confirmed that
// one (the local copy may lack what another machine wrote), so both are said.
func refusedOr(refusal, err error) error {
	if refusal != nil && errors.Is(err, app.ErrQueueWaiting) {
		return fmt.Errorf("%w; this was checked only on the local copy, which may be behind the backend, because %w", refusal, err)
	}
	return err
}

func newQueueCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "queue",
		Short: "List the writes not yet in the backend; retry or drop one",
		Long: "'work log', 'note feedback' and 'feature learnings --skip' answer once their request is stored on this " +
			"machine, and a background process writes it (F-0806). Lists, in the order of arrival, what waits and what " +
			"the backend refused (set aside, with the reason), each with its text.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return runQueueList(cmd, dir) },
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newQueueApplyCmd(&dir), newQueueRetryCmd(&dir), newQueueDropCmd(&dir))
	return cmd
}

func runQueueList(cmd *cobra.Command, dir string) error {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	all, err := app.QueuedRequests(ctx.repoDir)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if len(all) == 0 {
		fmt.Fprintln(out, "nothing waits: every write is in the backend")
		return nil
	}
	for _, r := range all {
		state := "waiting since " + r.At.Local().Format("2006-01-02 15:04")
		if r.Aside != "" {
			state = "set aside"
		}
		fmt.Fprintf(out, "%s  %s  %s\n", r.Code, state, r.What)
		if r.Aside != "" {
			fmt.Fprintf(out, "    refused: %s\n", r.Aside)
		}
		printLastFailure(out, r)
		if r.Text != "" {
			fmt.Fprintf(out, "    %s\n", strings.ReplaceAll(r.Text, "\n", "\n    "))
		}
	}
	return nil
}

func newQueueRetryCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "retry <code>",
		Short: "Write a set aside request now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			what := ""
			if all, err := app.QueuedRequests(ctx.repoDir); err == nil {
				for _, r := range all {
					if r.Code == args[0] {
						what = r.What
					}
				}
			}
			if err := app.RetryQueued(ctx.repoDir, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "written: %s (%s)\n", what, args[0])
			return nil
		},
	}
}

func newQueueDropCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "drop <code>",
		Short: "Discard a request, waiting or set aside: its text is not written",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			if err := app.DropQueued(ctx.repoDir, args[0]); errors.Is(err, app.ErrAlreadyWritten) {
				fmt.Fprintf(cmd.OutOrStdout(), "%s had already been written to the backend: taken out of the queue, nothing discarded\n", args[0])
				return nil
			} else if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "dropped %s\n", args[0])
			return nil
		},
	}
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
				// Marked also when the project did not open, else every call
				// would start another of these.
				if cacheDir := callCacheDir(cmd, args); cacheDir != "" {
					app.MarkQueueFailed(filepath.Join(cacheDir, "repo"), time.Now())
				}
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
	c := queueProcess(exe, projDir, log)
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }() // 'cerne ui' lives on: no child left a zombie
	return nil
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

// queueStale is how long a request waits before 'cerne next' says so.
const queueStale = 10 * time.Minute

// queuedOf is the queue 'cerne next' reads; an unreadable one lists nothing.
func queuedOf(repoDir string) []app.QueuedRequest {
	all, _ := app.QueuedRequests(repoDir)
	return all
}

// heldWrites is what 'cerne next' lists: the set aside and the stale ones.
func heldWrites(all []app.QueuedRequest, now time.Time) []app.QueuedRequest {
	var out []app.QueuedRequest
	for _, r := range all {
		if r.Aside != "" || now.Sub(r.At) > queueStale {
			out = append(out, r)
		}
	}
	return out
}

// printLastFailure says, on one line, why a waiting request did not go.
func printLastFailure(out io.Writer, r app.QueuedRequest) {
	if r.Aside != "" || r.LastError == "" {
		return
	}
	tries := "1 try"
	if r.Tries != 1 {
		tries = fmt.Sprintf("%d tries", r.Tries)
	}
	fmt.Fprintf(out, "    last try failed (%s): %s\n", tries, strings.Join(strings.Fields(r.LastError), " "))
}

// printHeldWrites prints them, each with what resolves it, and reports whether
// it printed.
func printHeldWrites(out io.Writer, held []app.QueuedRequest) bool {
	if len(held) == 0 {
		return false
	}
	fmt.Fprintf(out, "WRITE QUEUE (%d) — writes that are not in the backend ('cerne queue' shows their text)\n", len(held))
	for _, r := range held {
		if r.Aside != "" && r.Kind == "" { // unreadable: a retry always refuses it
			fmt.Fprintf(out, "  %s  set aside, %s: %s\n    discard it: cerne queue drop %s\n", r.Code, r.What, r.Aside, r.Code)
			continue
		}
		if r.Aside != "" {
			fmt.Fprintf(out, "  %s  set aside, %s: %s\n    write it: cerne queue retry %s · or discard it: cerne queue drop %s\n", r.Code, r.What, r.Aside, r.Code, r.Code)
			continue
		}
		fmt.Fprintf(out, "  %s  waiting since %s, %s\n", r.Code, r.At.Local().Format("2006-01-02 15:04"), r.What)
		printLastFailure(out, r)
		fmt.Fprintln(out, "    the next cerne call tries it again")
	}
	fmt.Fprintln(out)
	return true
}
