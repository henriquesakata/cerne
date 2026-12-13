package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0605 crit. 1: on the real command tree the block names the commands the
// agents miss (gauntlet judge-pack), leaves out hidden commands, help and
// completion, and fits in 1600 bytes.
func TestNamesOfTheRealTree(t *testing.T) {
	root := cli.Root()
	got := guide.Names(root)
	if len(got) > 1600 {
		t.Errorf("block is %d bytes, the cap is 1600", len(got))
	}
	var gauntlet string
	for _, ln := range strings.Split(got, "\n") {
		if strings.HasPrefix(ln, "gauntlet:") {
			gauntlet = ln
		}
	}
	if !strings.Contains(gauntlet, "judge-pack") {
		t.Errorf("no gauntlet line with judge-pack:\n%s", got)
	}
	words := strings.Fields(got)
	for _, c := range root.Commands() {
		if c.Hidden && c.Name() != "help" {
			for _, w := range words {
				if strings.TrimSuffix(w, ":") == c.Name() {
					t.Errorf("hidden command %q in the block", c.Name())
				}
			}
		}
	}
	for _, w := range words {
		if w == "help" || w == "completion" || w == "cerne" {
			t.Errorf("%q in the block", w)
		}
	}
}
