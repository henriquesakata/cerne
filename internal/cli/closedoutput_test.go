package cli

import (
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
