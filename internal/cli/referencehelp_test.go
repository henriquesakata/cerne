package cli

import (
	"strings"
	"testing"
)

// F-0503 crit. 2: the help of `reference` says which commands use the network,
// reference new included when references.archive is on.
func TestReferenceHelpNamesTheNetwork(t *testing.T) {
	out, err := execCerne(t, "reference", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"reference check", "reference archive", "reference new", "references.archive"} {
		if !strings.Contains(out, want) {
			t.Errorf("reference --help lacks %q:\n%s", want, out)
		}
	}
	out, err = execCerne(t, "reference", "check", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "the only command that touches the network") {
		t.Errorf("reference check --help still calls itself the only network command:\n%s", out)
	}
}

// B-0107: since F-0548 --informs of a reference accepts a research (Q-); the
// help of every reference command that lists the targets names it too.
func TestReferenceHelpListsResearchTarget(t *testing.T) {
	for _, sub := range []string{"new", "link", "list"} {
		out, err := execCerne(t, "reference", sub, "--help")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "RB-/N-/I-/Q-") {
			t.Errorf("reference %s --help lists the --informs targets without Q-:\n%s", sub, out)
		}
	}
}
