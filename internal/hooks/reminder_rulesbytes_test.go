package hooks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// F-0668 crit. 3: the SessionStart script hands `hook channel` the size of the
// rules it printed, by environment (a released cerne that does not know the
// variable ignores it, N-0134), and prints them as before.
func TestReminder_PassesRulesBytes(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "rules-bytes")
	stub := "#!/bin/sh\nif [ \"$2\" = channel ]; then printf '%s' \"$CERNE_HOOK_RULES_BYTES\" > '" + rec + "'; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	out := runReminder(t, dir)
	got, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("hook channel was not called: %v", err)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(string(got))); err != nil || n != len(out) || n == 0 {
		t.Fatalf("CERNE_HOOK_RULES_BYTES = %q, the script printed %d bytes", got, len(out))
	}
}
