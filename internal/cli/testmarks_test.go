package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// storedMarks are the marks files of the checkouts in the machine cache.
func storedMarks() []string {
	found, _ := filepath.Glob(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "*", "marks", "*.marks"))
	return found
}

// F-0822 crit. 3: next <id> and the complete answer from the stored marks,
// without opening the test file again.
func TestNextAndCompleteKeepTheTestMarks(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions do not stop the read here")
	}
	projDir, _ := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
	marksFile(t, projDir, "1, 2, 3")
	// stays readable: a scan that finds no test file leaves the rule inert
	mustWrite(t, filepath.Join(projDir, "b_test.go"), "package x\n")
	first := run(t, projDir, "next", "F-0001")
	file := filepath.Join(projDir, "a_test.go")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o644) })
	if got := run(t, projDir, "next", "F-0001"); got != first || strings.Contains(got, "criterion(s)") {
		t.Errorf("next, second call:\n%s\nfirst:\n%s", got, first)
	}
	if out, err := completeMarked(t, projDir); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
}

// F-0822 crit. 4: a --read-only MCP server reads the marks and stores nothing,
// with the next call of the CLI storing them.
func TestReadOnlyMCPStoresNoMarks(t *testing.T) {
	projDir, _ := markedCard(t, threeCriteria(false), bareResult+"Nada.\n")
	marksFile(t, projDir, "1")
	for _, f := range storedMarks() {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := jsonExec(projDir, true)([]string{"next", "F-0001"}, ""); err != nil {
		t.Fatal(err)
	}
	if found := storedMarks(); len(found) != 0 {
		t.Fatalf("stored under --read-only: %v", found)
	}
	run(t, projDir, "next", "F-0001")
	if found := storedMarks(); len(found) != 1 {
		t.Fatalf("stored by the CLI: %v", found)
	}
}
