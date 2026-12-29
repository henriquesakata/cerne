package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0775 crit. 4: the script keeps its own text when cerne cannot add the
// modules: an older binary answering the unknown subcommand with help, or one
// that fails (N-0021).
func TestReminder_ModuleRulesFailOpen(t *testing.T) {
	golden, err := os.ReadFile("testdata/session-start-gauntlet-on.golden")
	if err != nil {
		t.Fatal(err)
	}
	for name, answer := range map[string]string{
		"older binary": "echo 'Usage: cerne hook [command]'; exit 0",
		"failure":      "echo 'cerne project rules half'; exit 1",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			stub := "#!/bin/sh\nif [ \"$2\" = module-rules ]; then " + answer + "; fi\nif [ \"$2\" = gauntlet-rule ]; then exit 1; fi\nexit 0\n"
			if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			if out := runReminder(t, dir); out != string(golden) {
				t.Errorf("text changed:\n%s", out)
			}
		})
	}
}

// F-0775 crit. 4: what a capable cerne answers is what the session reads.
func TestReminder_ModuleRulesUsed(t *testing.T) {
	dir := t.TempDir()
	stub := "#!/bin/sh\nif [ \"$2\" = module-rules ]; then sed 's/DUPLICATE GUARD/MARKED GUARD/'; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	out := runReminder(t, dir)
	if !strings.Contains(out, "MARKED GUARD") || !strings.HasSuffix(out, "problem.\n") {
		t.Fatalf("the script did not print the filtered rules:\n%s", out)
	}
}
