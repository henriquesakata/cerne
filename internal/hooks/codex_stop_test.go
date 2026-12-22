package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The Stop hook of a Codex install, as releases wrote it before the flag.
const (
	codexStopPlain = "sh -c 'command -v cerne >/dev/null 2>&1 || exit 0; cerne hook stop-check 2>/dev/null || true'"                                                                                                                             // v0.4.0 to v0.11.0
	codexStopPath  = "sh -c 'command -v cerne >/dev/null 2>&1 || PATH=\"${PATH:+$PATH:}$HOME/go/bin:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin\"; command -v cerne >/dev/null 2>&1 || exit 0; cerne hook stop-check 2>/dev/null || true'" // v0.12.0 to v0.20.6
)

// installOverStop writes a hooks.json whose Stop event runs cmds, one group
// each, installs twice and returns the Stop commands left.
func installOverStop(t *testing.T, cmds ...string) []string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, ".codex", "hooks.json")
	var groups []any
	for _, c := range cmds {
		groups = append(groups, map[string]any{"hooks": []any{map[string]any{"type": "command", "command": c}}})
	}
	raw, err := json.Marshal(map[string]any{"hooks": map[string]any{"Stop": groups}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	results, err := Install(dir, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(results)[".codex/hooks.json"]; st != StatusUnchanged || string(first) != string(second) {
		t.Errorf("second run status = %q, changed = %v", st, string(first) != string(second))
	}
	var out []string
	for _, e := range codexEntries(t, second, "Stop") {
		out = append(out, e[1:]) // no matcher: drop the "|"
	}
	return out
}

// B-0145: the install wires Stop with Codex's envelope; each command a release
// wrote before, and the bare one, is rewritten, leaving one Stop hook.
func TestInstallCodexStopFormat(t *testing.T) {
	want := []string{failOpenCmd("cerne hook stop-check --format codex")}
	for name, cmds := range map[string][]string{
		"fresh":          nil,
		"v0.4.0":         {codexStopPlain},
		"v0.12.0":        {codexStopPath},
		"bare":           {"cerne hook stop-check"},
		"old beside new": {codexStopPath, want[0]},
		"bare after new": {want[0], "cerne hook stop-check"},
	} {
		if got := installOverStop(t, cmds...); !slices.Equal(got, want) {
			t.Errorf("%s: Stop = %q", name, got)
		}
	}
}

// B-0145: a command no release wrote is the person's: kept byte for byte,
// with cerne's hook added beside it.
func TestInstallCodexStopKeepsHandEdits(t *testing.T) {
	for _, mine := range []string{
		"sh -c 'command -v cerne >/dev/null 2>&1 || exit 0; ./mine.sh; cerne hook stop-check 2>/dev/null || true'",
		"sh -c 'command -v cerne >/dev/null 2>&1 || exit 0; CERNE_NO_AGENT_HOOKS=1 cerne hook stop-check 2>/dev/null || true'",
		"/usr/local/bin/cerne hook stop-check",
		"./mine.sh",
	} {
		want := []string{mine, failOpenCmd("cerne hook stop-check --format codex")}
		if got := installOverStop(t, mine); !slices.Equal(got, want) {
			t.Errorf("Stop = %q, want %q", got, want)
		}
	}
}
