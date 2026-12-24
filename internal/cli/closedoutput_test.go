package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// B-0161: a renamed command would silently leave the list and outlive its reader.
func TestEndlessCommandsExist(t *testing.T) {
	for path := range endless {
		cmd, _, err := Root().Find(strings.Fields(path)[1:])
		if err != nil || cmd.CommandPath() != path {
			t.Errorf("no command %q (found %q, %v)", path, cmd.CommandPath(), err)
		}
	}
}

// B-0161: 'cerne mcp' runs commands in process, with its own writer: they must
// not change the signals of the server around them.
func TestInProcessCommandKeepsItsHostOutput(t *testing.T) {
	root := Root()
	root.SetOut(&bytes.Buffer{})
	surviveClosedOutput(root)
	if root.ErrOrStderr() != os.Stderr {
		t.Error("an in-process command changed the output of its host")
	}
}
