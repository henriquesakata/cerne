package hooks

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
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

// B-0190: the script also hands `hook channel` the characters of the rules,
// which is what the limit of a session start counts, in a variable of its own
// (N-0134: an older cerne still reads the bytes).
func TestReminder_PassesRulesChars(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "rules-chars")
	stub := "#!/bin/sh\nif [ \"$2\" = channel ]; then printf '%s' \"$CERNE_HOOK_RULES_CHARS\" > '" + rec + "'; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	out := runReminder(t, dir)
	got, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("hook channel was not called: %v", err)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(string(got))); err != nil || n != utf8.RuneCountInString(out) || n == len(out) {
		t.Fatalf("CERNE_HOOK_RULES_CHARS = %q, the script printed %d characters in %d bytes", got, utf8.RuneCountInString(out), len(out))
	}
}
