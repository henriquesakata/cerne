package guide_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0605 crit. 1: on the real tree the line names gauntlet and accept, no
// subcommand (judge-pack), no hidden command, help or completion; it ends with
// the guide sentence and the two lines fit in 700 bytes.
func TestNamesOfTheRealTree(t *testing.T) {
	root := cli.Root()
	got := guide.Names(root)
	if len(got) > 700 {
		t.Errorf("block is %d bytes, the cap is 700", len(got))
	}
	if !strings.HasSuffix(got, "Run `cerne guide \"<your question>\"` to learn how to use any of them.") {
		t.Errorf("does not end with the guide sentence:\n%s", got)
	}
	line, _, _ := strings.Cut(got, "\n")
	names := strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "cerne commands (names only): "), "."), ", ")
	has := func(n string) bool { return slices.Contains(names, n) }
	for _, want := range []string{"gauntlet", "accept"} {
		if !has(want) {
			t.Errorf("%q missing from %v", want, names)
		}
	}
	for _, bad := range []string{"judge-pack", "help", "completion", "cerne"} {
		if has(bad) {
			t.Errorf("%q in the names", bad)
		}
	}
	for _, c := range root.Commands() {
		if c.Hidden && has(c.Name()) {
			t.Errorf("hidden command %q in the names", c.Name())
		}
	}
	if !slices.IsSorted(names) {
		t.Errorf("names are not alphabetical: %v", names)
	}
}
