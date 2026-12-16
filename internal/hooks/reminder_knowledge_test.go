package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeRulesCerne is a cerne stub whose `hook session-rules` prints block and
// exits with code; gauntlet-rule fails (the script then prints the static item); every other call exits 0 silently.
func fakeRulesCerne(t *testing.T, block string, code int) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$2\" = session-rules ]; then printf '%s' '" + block + "'; exit " + string(rune(0x30+code)) + "; fi\n[ \"$2\" = gauntlet-rule ] && exit 1\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "cerne"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestReminder_KnowledgeRules: F-0547 crit. 5, 6 — a block from `cerne hook
// session-rules` is the whole rules text; with no output, a failure or no
// cerne at all, the text is today's golden.
func TestReminder_KnowledgeRules(t *testing.T) {
	golden, err := os.ReadFile("testdata/session-start-gauntlet-on.golden")
	if err != nil {
		t.Fatal(err)
	}
	const block = "KNOWLEDGE RULES BLOCK"
	if got := runReminder(t, fakeRulesCerne(t, block, 0)); got != block+"\n" {
		t.Fatalf("knowledge block: got %q, want only the block", got)
	}
	// F-0547 crit. 5
	if got := runReminder(t, fakeRulesCerne(t, "", 0)); got != string(golden) {
		t.Fatalf("empty session-rules: text differs from golden\n got: %q", got)
	}
	// F-0547 crit. 6
	if got := runReminder(t, fakeRulesCerne(t, block, 1)); got != string(golden) {
		t.Fatalf("session-rules fails: text differs from golden\n got: %q", got)
	}
	// B-0121
	if got := runReminder(t, t.TempDir()); got != string(golden) {
		t.Fatalf("no cerne: text differs from golden\n got: %q", got)
	}
}
