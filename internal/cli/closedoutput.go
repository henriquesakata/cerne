package cli

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/mattn/go-isatty"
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
	root := cmd.Root()
	// Another writer: cerne mcp runs this command in process, and its signals
	// are the server's.
	if endless[cmd.CommandPath()] || underCount(root.OutOrStdout()) != os.Stdout {
		return
	}
	// Notify, not Ignore: an ignored signal would be inherited by the git
	// processes cerne runs. Nobody reads the channel; the write gets EPIPE.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	// A terminal never closes on its writer, and a program cerne runs (brew)
	// draws its progress only when it gets the terminal itself.
	if !isatty.IsTerminal(os.Stdout.Fd()) {
		dropUnread(root.OutOrStdout(), os.Stdout, root.SetOut)
	}
	if underCount(root.ErrOrStderr()) == os.Stderr && !isatty.IsTerminal(os.Stderr.Fd()) {
		dropUnread(root.ErrOrStderr(), os.Stderr, root.SetErr)
	}
}

// dropUnread puts unreadOK on f's stream, under the byte counter when there is one.
func dropUnread(stream io.Writer, f *os.File, set func(io.Writer)) {
	if c, ok := stream.(*countWriter); ok {
		c.w = unreadOK{f}
		return
	}
	set(unreadOK{f})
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
