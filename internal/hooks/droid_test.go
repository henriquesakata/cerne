package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0569 crit. 1: the .factory folder means the project uses Droid.
func TestDetectDroid(t *testing.T) {
	dir := t.TempDir()
	if slices.Contains(DetectProviders(dir), ProviderDroid) {
		t.Fatal("droid detected without .factory/")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".factory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(DetectProviders(dir), ProviderDroid) {
		t.Fatalf("droid not detected with .factory/: %v", DetectProviders(dir))
	}
	if ConfigDir(ProviderDroid) != ".factory" {
		t.Fatalf("ConfigDir(droid) = %q", ConfigDir(ProviderDroid))
	}
}

// F-0569 crit. 1, 8: the hooks fold into .factory/settings.json, every event
// wired, the team's keys and hooks kept, idempotent.
func TestInstallDroidHooks(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, ".factory", "settings.json")
	writeFile(t, settings, `{"model":"custom","hooks":{"PreToolUse":[{"matcher":"Execute","hooks":[{"type":"command","command":"echo team"}]}]}}`)

	results, err := Install(dir, ProviderDroid)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"echo team", `"model": "custom"`,
		"cerne hook session-context --format droid",
		"cerne hook prompt-notes",
		`"Edit|Create|ApplyPatch"`, "cerne hook work-gate --format droid",
		"cerne hook bind-work --format droid", "cerne hook provenance",
		"cerne hook tool-notes --after --format droid",
		"cerne hook stop-check",
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("settings.json missing %q:\n%s", want, raw)
		}
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop"} {
		if len(doc.Hooks[ev]) == 0 {
			t.Fatalf("event %s not wired:\n%s", ev, raw)
		}
	}
	r, ok := resultFor(results, ".factory/settings.json")
	if !ok || r.Status != StatusUpdated {
		t.Fatalf("settings.json result = %+v (found %v), want updated", r, ok)
	}
	// F-0569 crit. 6: the install says the TUI only runs hooks in a trusted folder.
	if !strings.Contains(r.Note, "trusted") {
		t.Fatalf("no trust note on the hooks result: %q", r.Note)
	}
	if st := statuses(results)["droid: subagent-context"]; st != StatusSkipped {
		t.Fatalf("subagent degradation not reported: %v", results)
	}
	if st := DroidHooksState(dir); st != FileOK {
		t.Fatalf("DroidHooksState = %s, want ok", st)
	}

	results, err = Install(dir, ProviderDroid)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Status != StatusUnchanged && r.Status != StatusSkipped {
			t.Errorf("second install %s = %s, want unchanged/skipped", r.Asset, r.Status)
		}
	}
}

// F-0569 crit. 1: a .factory/hooks.json outranks settings.json in Droid, so
// writing ours to settings.json could be hidden, and writing hooks.json could
// hide the team's: neither is touched, and the result says what to do.
func TestInstallDroidLeavesTeamHooksFile(t *testing.T) {
	dir := t.TempDir()
	team := `{"PreToolUse":[{"matcher":"Execute","hooks":[{"type":"command","command":"echo team"}]}]}`
	writeFile(t, filepath.Join(dir, ".factory", "hooks.json"), team)

	results, err := Install(dir, ProviderDroid)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := resultFor(results, ".factory/settings.json")
	if r.Status != StatusSkipped || !strings.Contains(r.Note, "hooks.json") {
		t.Fatalf("hooks result = %+v, want skipped naming hooks.json", r)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, ".factory", "hooks.json")); string(raw) != team {
		t.Fatalf("team hooks.json changed:\n%s", raw)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, ".factory", "settings.json")); err == nil && strings.Contains(string(raw), "cerne hook") {
		t.Fatalf("cerne hooks written to settings.json under a team hooks.json:\n%s", raw)
	}
}

// F-0569 crit. 8: a settings.json that is not JSON stays as it is.
func TestInstallDroidCorruptSettings(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, ".factory", "settings.json")
	writeFile(t, settings, "{not json")
	results, err := Install(dir, ProviderDroid)
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(results)[".factory/settings.json"]; st != StatusSkipped {
		t.Fatalf("corrupt settings.json = %s, want skipped", st)
	}
	if raw, _ := os.ReadFile(settings); string(raw) != "{not json" {
		t.Fatalf("corrupt settings.json rewritten:\n%s", raw)
	}
}

// F-0569 crit. 5, 8: the cerne server joins .factory/mcp.json, run directly
// (no shell, N-0104), the other servers kept; a different cerne entry and a
// corrupt file are left alone.
func TestInstallDroidMCP(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".factory", "mcp.json")
	writeFile(t, path, `{"mcpServers":{"other":{"command":"other-mcp"}}}`)

	results, err := Install(dir, ProviderDroid)
	if err != nil {
		t.Fatal(err)
	}
	if st := statuses(results)["droid: mcp.json"]; st != StatusUpdated {
		t.Fatalf("mcp.json = %s, want updated", st)
	}
	var doc struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Servers["other"].Command != "other-mcp" {
		t.Fatalf("other server lost:\n%s", raw)
	}
	if c := doc.Servers["cerne"]; c.Command != "cerne" || !slices.Equal(c.Args, []string{"mcp"}) {
		t.Fatalf("cerne server = %+v:\n%s", c, raw)
	}
	if st := DroidMCPState(dir); st != FileOK {
		t.Fatalf("DroidMCPState = %s, want ok", st)
	}

	mine := `{"mcpServers":{"cerne":{"command":"/opt/cerne","args":["mcp"]}}}`
	writeFile(t, path, mine)
	results, _ = Install(dir, ProviderDroid)
	if st := statuses(results)["droid: mcp.json"]; st != StatusSkipped {
		t.Fatalf("different cerne entry = %s, want skipped", st)
	}
	if raw, _ := os.ReadFile(path); string(raw) != mine {
		t.Fatalf("different cerne entry rewritten:\n%s", raw)
	}
	if st := DroidMCPState(dir); st != FileDivergent {
		t.Fatalf("DroidMCPState = %s, want divergent", st)
	}

	writeFile(t, path, "{broken")
	results, _ = Install(dir, ProviderDroid)
	if st := statuses(results)["droid: mcp.json"]; st != StatusSkipped {
		t.Fatalf("corrupt mcp.json = %s, want skipped", st)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{broken" {
		t.Fatalf("corrupt mcp.json rewritten:\n%s", raw)
	}
}

// F-0569 crit. 7: the session-start check names a Droid file that lost some
// cerne hooks, and stays quiet on a settings.json with none of them.
func TestStaleDroidHooks(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, ".factory", "settings.json")
	writeFile(t, settings, `{"model":"custom"}`)
	if slices.Contains(Stale(dir), "droid: .factory/settings.json") {
		t.Fatal("a settings.json without cerne hooks is flagged")
	}
	writeFile(t, settings, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"cerne hook stop-check"}]}]}}`)
	if !slices.Contains(Stale(dir), "droid: .factory/settings.json") {
		t.Fatalf("partial droid hooks not flagged: %v", Stale(dir))
	}
}
