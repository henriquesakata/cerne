package cli

import (
	"strings"
	"testing"
)

// F-0802 crit. 9: the help of the three commands tells the flow.
func TestHelpTellsTheSecondVote(t *testing.T) {
	for cmd, wants := range map[string][]string{
		"bug verify":        {"--handled-by", "second vote", "go to a person"},
		"feature reject":    {"gates.bug_check", "second vote", "a person"},
		"feature supersede": {"gates.bug_check", "second vote", "a person"},
	} {
		out := runOK(t, append(strings.Fields(cmd), "--help")...)
		wantAll(t, cmd+" --help", out, wants...)
	}
}
