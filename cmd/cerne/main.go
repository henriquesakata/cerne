package main

import (
	"os"

	"github.com/henriquesakata/cerne/internal/cli"
)

func main() {
	if err := cli.Execute(cli.Root(), os.Args[1:]); err != nil {
		cli.NoteWriteAfterError(os.Stderr)
		os.Exit(cli.ExitCode(err))
	}
}
