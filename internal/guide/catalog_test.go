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

// F-0605 crit. 1: the compact block names each group with its subcommands, one
// "also:" line for the commands with none, and leaves hidden ones, help and
// completion out.
func TestNamesGroupsAndAlsoLine(t *testing.T) {
	root := testTree()
	root.AddCommand(&cobra.Command{Use: "solo", Short: "alone", Run: func(*cobra.Command, []string) {}})
	root.AddCommand(&cobra.Command{Use: "completion", Short: "shell completion", Run: func(*cobra.Command, []string) {}})
	got := Names(root)
	want := "COMMANDS:\nwidget: frob\nalso: solo"
	if got != want {
		t.Fatalf("Names =\n%q\nwant\n%q", got, want)
	}
}
