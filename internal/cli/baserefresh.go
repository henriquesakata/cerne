package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// The update of the linked bases at pull and next (F-0763).

// baseRefreshCap is how long pull and next wait for the bases that already
// have a copy.
var baseRefreshCap = 5 * time.Second

// baseFresh is how recent a copy is left alone, as the read refresh of the
// project's own clone does (SafePull).
const baseFresh = 60 * time.Second

// refreshBases is the update of pull and next: one detached child per base,
// all started before any is waited for. Only the bases that have a copy are
// waited for, baseRefreshCap in all; a child past it finishes on its own. What
// could not be updated is said on stderr.
func refreshBases(cmd *cobra.Command, ctx projCtx) {
	bases, notices := app.OpenBases(ctx.projDir)
	stderr := cmd.ErrOrStderr()
	if len(bases) == 0 {
		printNotices(stderr, notices)
		return
	}
	started := map[string]<-chan struct{}{}
	for _, b := range bases {
		if b.RepoDir != "" && b.Notice == "" && gitback.SyncedWithin(b.RepoDir, baseFresh) && !b.IndexFailed() {
			continue
		}
		done, err := startBaseRefresh(ctx.projDir, ctx.repoDir+".base-"+b.Name+".log", b)
		if err != nil {
			fmt.Fprintf(stderr, "cerne: the update of base %s did not start: %v\n", b.Name, err)
			continue
		}
		started[b.Name] = done
	}
	capped, cancel := context.WithTimeout(context.Background(), baseRefreshCap)
	defer cancel()
	late := map[string]bool{}
	for _, b := range bases {
		if done := started[b.Name]; done != nil && b.RepoDir != "" {
			select {
			case <-done:
			case <-capped.Done():
				select {
				case <-done:
				default:
					late[b.Name] = true
				}
			}
		}
	}
	after, _ := app.OpenBases(ctx.projDir)
	for _, b := range after {
		if w := app.BaseNameWarning(b.Name); w != "" {
			printNotices(stderr, []string{w})
		}
		switch {
		case late[b.Name] && b.RepoDir != "":
			fmt.Fprintf(stderr, "cerne: base %s is still updating; the copy in use is from %s\n", b.Name, app.CopyDate(b.SyncedAt))
		case b.RepoDir == "" && running(started[b.Name]):
			fmt.Fprintf(stderr, "cerne: %s (being made now, in the background)\n", b.Notice)
		case b.Notice != "":
			printNotices(stderr, []string{b.Notice})
		}
	}
}

// running reports a started update that has not ended.
func running(done <-chan struct{}) bool {
	select {
	case <-done:
		return false
	default:
		return done != nil
	}
}

// startBaseRefresh spawns the update of one base and returns a channel closed
// when it ends. A var so tests run it in process.
var startBaseRefresh = func(projDir, logPath string, b app.Base) (<-chan struct{}, error) {
	done := make(chan struct{})
	exe, err := sessionRefreshExe()
	if err != nil {
		return nil, err
	}
	// Under `go test` the executable is the test binary (see startSessionRefresh).
	if strings.HasSuffix(strings.TrimSuffix(exe, ".exe"), ".test") {
		close(done)
		return done, nil
	}
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	c := baseRefreshCmd(exe, projDir, b.Name, log)
	if err := c.Start(); err != nil {
		return nil, err
	}
	go func() {
		_ = c.Wait()
		close(done)
	}()
	return done, nil
}

// baseRefreshCmd is the detached child: no stdin, and stdout and stderr in
// log, never the parent's pipes, so a harness reading them is not held.
func baseRefreshCmd(exe, projDir, name string, log *os.File) *exec.Cmd {
	c := exec.Command(exe, "hook", "refresh-base", "--base", name, "--dir", projDir)
	c.Dir = projDir
	c.Stdin = nil // /dev/null
	c.Stdout = log
	c.Stderr = log
	c.Env = project.Backgrounded(os.Environ())
	return c
}

// newHookRefreshBaseCmd is that child. Errors go to stderr, the parent's log,
// and the exit is always 0.
func newHookRefreshBaseCmd() *cobra.Command {
	var dir, name string
	cmd := &cobra.Command{
		Use:    "refresh-base",
		Short:  "Hook plumbing: update the copy of one linked base (F-0763)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			bases, err := project.LinkedBases(dir)
			for _, b := range bases {
				if b.Name == name {
					err = app.RefreshBase(dir, b)
				}
			}
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "project directory")
	cmd.Flags().StringVar(&name, "base", "", "name of the linked base")
	return cmd
}
