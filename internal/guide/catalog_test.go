package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestCatalogGroupsVisibleCommandsFromTheTree pins F-0399 adjustment 3: the
// catalog is built from the cobra tree (group, then one line per visible
// command with its Short), a hidden command stays out, and the last line says
// how to ask for more.
func TestCatalogGroupsVisibleCommandsFromTheTree(t *testing.T) {
	got := Catalog(testTree())
	for _, want := range []string{
		"widget  widget group",
		"  cerne widget frob  frobnicate a widget",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("catalog lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "secret") || strings.Contains(got, "internal") {
		t.Errorf("hidden command leaked:\n%s", got)
	}
	if last := got[strings.LastIndex(strings.TrimRight(got, "\n"), "\n")+1:]; strings.TrimRight(last, "\n") != `ask: cerne guide "<feature>" for how to use it` {
		t.Errorf("last line = %q", last)
	}
}

// F-0605 crit. 1: the names line lists the visible top-level commands in
// alphabetical order, with no subcommand, hidden command, help or completion,
// then the sentence that points to cerne guide.
func TestNamesIsTwoLinesOfTopLevelNames(t *testing.T) {
	root := testTree()
	root.AddCommand(&cobra.Command{Use: "solo", Short: "alone", Run: func(*cobra.Command, []string) {}})
	root.AddCommand(&cobra.Command{Use: "completion", Short: "shell completion", Run: func(*cobra.Command, []string) {}})
	want := "cerne commands (names only): solo, widget.\nRun `cerne guide \"<your question>\"` to learn how to use any of them."
	if got := Names(root); got != want {
		t.Fatalf("Names =\n%q\nwant\n%q", got, want)
	}
}
