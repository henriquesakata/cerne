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
// does not change, until release runs (F-0822); feature complete, which reads
// the entity lists at every step, keeps them too (F-0826). The commands that
// stay up beside other writers keep nothing.
func keepEvents(root *cobra.Command, args []string) (release func()) {
	path := ""
	if cmd, _, err := root.Find(args); err == nil { // an unknown word: cobra refuses it
		path = strings.TrimPrefix(cmd.CommandPath(), root.CommandPath()+" ")
	}
	switch path {
	case "mcp", "serve", "ui":
		return func() {}
	case "feature complete":
		events, lists := store.KeepEvents(lockCount), store.Remember()
		return func() { lists(); events() }
	}
	return store.KeepEvents(lockCount)
}
