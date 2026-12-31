package cost

import (
	"os"
	"path/filepath"
	"testing"
)

// Only another project's ledger naming the session counts: not this one's, and
// a sibling that has none, or an unreadable one, says nothing (B-0191).
func TestNamedElsewhere(t *testing.T) { // B-0191
	root := t.TempDir()
	mine := filepath.Join(root, "mine")
	for _, d := range []string{mine, filepath.Join(root, "empty"), filepath.Join(root, "broken", ledgerFile), filepath.Join(root, "other")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bindAt(t, mine, "s", "", "F-0001", at(1))
	bindAt(t, filepath.Join(root, "other"), "longer-s", "", "F-0001", at(1))
	if NamedElsewhere(mine, "s") {
		t.Fatal("named only here")
	}
	bindAt(t, filepath.Join(root, "other"), "s", "", "F-0001", at(2))
	if !NamedElsewhere(mine, "s") {
		t.Fatal("the other project names it")
	}
}
