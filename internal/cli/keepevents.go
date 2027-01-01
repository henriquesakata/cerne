package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// lockCount is a variable so a test can see each read of the kept event log.
var lockCount = gitback.LockCount

// keepEvents has the command of args decode the event log once while the log
// does not change, until release runs (F-0822).
func keepEvents(root *cobra.Command, args []string) (release func()) {
	if !runsAndEnds(root, args) {
		return func() {}
	}
	return store.KeepEvents(lockCount)
}

// runsAndEnds is false for the commands that stay up beside other writers:
// they read the event log every time.
func runsAndEnds(root *cobra.Command, args []string) bool {
	cmd, _, err := root.Find(args)
	if err != nil {
		return true // an unknown word: cobra refuses it
	}
	switch strings.TrimPrefix(cmd.CommandPath(), root.CommandPath()+" ") {
	case "mcp", "serve", "ui":
		return false
	}
	return true
}
