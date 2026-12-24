package cli

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// endless are the commands that run until something stops them. Their reader
// leaving (`cerne room watch … | head -1`) is one of those things, so they keep
// the default SIGPIPE, which ends the process.
var endless = map[string]bool{
	"cerne feature wait": true,
	"cerne mcp":          true,
	"cerne room read":    true,
	"cerne room watch":   true,
	"cerne serve":        true,
	"cerne ui":           true,
}

// surviveClosedOutput lets cmd finish when nobody reads its output anymore
// (B-0161): `cerne push 2>&1 | head -1` used to die by SIGPIPE at the next
// progress line, before the commit, and the pipeline still exited 0.
func surviveClosedOutput(cmd *cobra.Command) {
	if endless[cmd.CommandPath()] {
		return
	}
	// Notify, not Ignore: an ignored signal would be inherited by the git
	// processes cerne runs. Nobody reads the channel; the write gets EPIPE.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	root := cmd.Root()
	if root.OutOrStdout() == os.Stdout {
		root.SetOut(unreadOK{os.Stdout})
	}
	if root.ErrOrStderr() == os.Stderr {
		root.SetErr(unreadOK{os.Stderr})
	}
}

// unreadOK drops what its reader left without reading, so a command that
// returns its write errors does not stop halfway either.
type unreadOK struct{ w io.Writer }

func (u unreadOK) Write(p []byte) (int, error) {
	n, err := u.w.Write(p)
	if errors.Is(err, syscall.EPIPE) {
		return len(p), nil
	}
	return n, err
}
