package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B-0145: the install wires Stop with Codex's envelope, and an install made
// before the flag is rewritten in place, never doubled.
func TestInstallCodexStopFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".codex", "hooks.json")
	stop := func() []string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return codexEntries(t, raw, "Stop")
	}
	want := "|" + failOpenCmd("cerne hook stop-check --format codex")

	if _, err := Install(dir, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if got := stop(); len(got) != 1 || got[0] != want {
		t.Fatalf("fresh Stop = %q", got)
	}

	// An install from before: the bare command, under an older PATH wrapper,
	// beside a hook of the person's own.
	old := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"sh -c 'command -v cerne >/dev/null 2>&1 || exit 0; cerne hook stop-check 2>/dev/null || true'"}]},{"hooks":[{"type":"command","command":"./mine.sh"}]}]}}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err := Install(dir, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(results)[".codex/hooks.json"]; st != StatusUpdated {
		t.Errorf("status = %q", st)
	}
	if got := stop(); len(got) != 2 || got[0] != want || !strings.HasSuffix(got[1], "./mine.sh") {
		t.Fatalf("renewed Stop = %q", got)
	}
	results, err = Install(dir, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(results)[".codex/hooks.json"]; st != StatusUnchanged {
		t.Errorf("second run status = %q", st)
	}
}
