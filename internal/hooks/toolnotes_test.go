package hooks

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type settingsHooks struct {
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func readSettingsHooks(t *testing.T, path string) (settingsHooks, []byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s settingsHooks
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	return s, b
}

// wired reports whether event carries an entry with matcher whose command
// contains cmd.
func (s settingsHooks) wired(event, matcher, cmd string) bool {
	for _, e := range s.Hooks[event] {
		for _, h := range e.Hooks {
			if e.Matcher == matcher && strings.Contains(h.Command, cmd) {
				return true
			}
		}
	}
	return false
}

// TestInstall_WiresToolNotesBefore (F-0457 criterion 8): Claude Code gets the
// tool-notes script under PreToolUse/Bash, idempotently, next to the work
// gate; the asset table lists it, so a project installed before it is told
// its hooks are stale (F-0405).
func TestInstall_WiresToolNotesBefore(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, ".claude", "hooks", toolNotesScript))
	if err != nil {
		t.Fatalf("tool-notes script not installed: %v", err)
	}
	for _, want := range []string{"cerne hook tool-notes", "exit 0", "CERNE_NO_AGENT_HOOKS"} {
		if !strings.Contains(string(script), want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	settings := filepath.Join(dir, ".claude", "settings.json")
	s, b := readSettingsHooks(t, settings)
	if !s.wired("PreToolUse", "Bash", toolNotesScript) || !s.wired("PreToolUse", "Edit|Write", gateScript) {
		t.Fatalf("PreToolUse wiring:\n%s", b)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(settings); string(again) != string(b) {
		t.Fatalf("second install changed settings.json:\n%s", again)
	}
	if !slices.ContainsFunc(Assets(), func(a Asset) bool {
		return a.Script == toolNotesScript && a.Event == "PreToolUse" && a.Matcher == "Bash"
	}) {
		t.Fatal("Assets() does not list the tool-notes hook")
	}
	if err := os.Remove(filepath.Join(dir, ".claude", "hooks", toolNotesScript)); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(Stale(dir), toolNotesScript) {
		t.Fatalf("Stale = %v, want it to name %s", Stale(dir), toolNotesScript)
	}
}

// TestInstallCodex_WiresToolNotes (F-0457 criterion 8): Codex runs tool-notes
// before a Bash call, in its own format.
func TestInstallCodex_WiresToolNotes(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	s, b := readSettingsHooks(t, filepath.Join(dir, ".codex", "hooks.json"))
	if !s.wired("PreToolUse", "Bash", "cerne hook tool-notes --format codex") {
		t.Fatalf("codex PreToolUse:\n%s", b)
	}
}

// TestInstall_WiresToolNotesAfter (F-0457 criterion 8): the .claude settings
// carry a PostToolUse/Bash|Edit|Write entry for Cursor's third-party import;
// its script leaves at once outside Cursor (no CURSOR_VERSION), so Claude
// Code pays no process for it.
func TestInstall_WiresToolNotesAfter(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, ".claude", "hooks", afterNotesScript))
	if err != nil {
		t.Fatalf("after-notes script not installed: %v", err)
	}
	for _, want := range []string{"cerne hook tool-notes --after", "CURSOR_VERSION", "CERNE_NO_AGENT_HOOKS", "exit 0"} {
		if !strings.Contains(string(script), want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	s, b := readSettingsHooks(t, filepath.Join(dir, ".claude", "settings.json"))
	if !s.wired("PostToolUse", "Bash|Edit|Write|Skill", afterNotesScript) {
		t.Fatalf("PostToolUse wiring:\n%s", b)
	}
	if !slices.ContainsFunc(Assets(), func(a Asset) bool {
		return a.Script == afterNotesScript && a.Event == "PostToolUse" && a.Matcher == "Bash|Edit|Write|Skill"
	}) {
		t.Fatal("Assets() does not list the after-notes hook")
	}
	// F-0667 crit. 1: outside Cursor a Skill payload reaches cerne on stdin;
	// any other tool still costs no cerne process.
	stdout, _, called := runAsset(t, dir, afterNotesScript, "CURSOR_VERSION=")
	if called || stdout != "" {
		t.Fatalf("outside Cursor a Bash call must not run cerne (called=%v, out %q)", called, stdout)
	}
	for _, sp := range []string{`"tool_name":"Skill"`, `"tool_name": "Skill"`} {
		payload := `{"session_id":"s",` + sp + `,"tool_input":{"skill":"x"}}`
		stdout, _, called = runAssetStdin(t, dir, afterNotesScript, payload, "CURSOR_VERSION=")
		if !called || strings.TrimSpace(stdout) != payload {
			t.Fatalf("a Skill payload must reach cerne on stdin (called=%v, out %q)", called, stdout)
		}
	}
	if _, _, called := runAsset(t, dir, afterNotesScript, "CURSOR_VERSION=3.25.6"); !called {
		t.Fatal("inside Cursor the script must run cerne")
	}
}

// TestInstallGeminiCopilot_WiresToolNotes (F-0457 criterion 8): Gemini's
// AfterTool and Copilot's PostToolUse run tool-notes --after in their format.
func TestInstallGeminiCopilot_WiresToolNotes(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, ProviderGemini); err != nil {
		t.Fatal(err)
	}
	s, b := readSettingsHooks(t, filepath.Join(dir, ".gemini", "settings.json"))
	if !s.wired("AfterTool", "run_shell_command|write_file|replace", "cerne hook tool-notes --after --format gemini") {
		t.Fatalf("gemini AfterTool:\n%s", b)
	}
	if _, err := Install(dir, ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".github", "hooks", "cerne.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"bash", "create|edit|apply_patch"} {
		if !copilotWired(t, raw, "postToolUse", m, "cerne hook tool-notes --after --format copilot") {
			t.Fatalf("copilot PostToolUse %s:\n%s", m, raw)
		}
	}
}

// copilotWired reports whether Copilot's hook file runs invocation under
// event with matcher.
func copilotWired(t *testing.T, raw []byte, event, matcher, invocation string) bool {
	t.Helper()
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Bash    string `json:"bash"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, e := range doc.Hooks[event] {
		if e.Matcher == matcher && strings.Contains(e.Bash, invocation) {
			return true
		}
	}
	return false
}

// TestInstallUpgradesProviderFiles (critic finding 14): a .codex/hooks.json or
// .gemini/settings.json written by a release before F-0457 gains the
// tool-notes entry once, keeps a team's own entry, and a reinstall changes
// nothing.
func TestInstallUpgradesProviderFiles(t *testing.T) {
	for _, tc := range []struct {
		p           Provider
		file, event string
		matcher     string
		cmd         string
		old         string
	}{
		{ProviderCodex, ".codex/hooks.json", "PreToolUse", "Bash", "cerne hook tool-notes --format codex",
			`{"hooks":{"PreToolUse":[{"matcher":"Edit|Write","hooks":[{"type":"command","command":"cerne hook work-gate"}]},{"matcher":"Bash","hooks":[{"type":"command","command":"echo team"}]}]}}`},
		{ProviderGemini, ".gemini/settings.json", "AfterTool", "run_shell_command|write_file|replace", "cerne hook tool-notes --after --format gemini",
			`{"hooks":{"AfterTool":[{"matcher":"run_shell_command","hooks":[{"type":"command","command":"cerne hook bind-work --format gemini"}]},{"matcher":"read_file","hooks":[{"type":"command","command":"echo team"}]}]}}`},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, filepath.FromSlash(tc.file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(tc.old), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Install(dir, tc.p); err != nil {
			t.Fatal(err)
		}
		s, b := readSettingsHooks(t, path)
		if !s.wired(tc.event, tc.matcher, tc.cmd) || !strings.Contains(string(b), "echo team") {
			t.Fatalf("%s upgrade:\n%s", tc.p, b)
		}
		if n := strings.Count(string(b), tc.cmd); n != 1 {
			t.Fatalf("%s: tool-notes wired %d times:\n%s", tc.p, n, b)
		}
		if _, err := Install(dir, tc.p); err != nil {
			t.Fatal(err)
		}
		if again, _ := os.ReadFile(path); string(again) != string(b) {
			t.Fatalf("%s: reinstall changed the file:\n%s", tc.p, again)
		}
	}
}

// F-0667 crit. 1: renewal moves the entry a project got before Skill joined
// the matcher, and only ours.
func TestInstallUpgradesAfterNotesMatcher(t *testing.T) {
	fresh := t.TempDir()
	if _, err := Install(fresh); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(fresh, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(string(want), `"Bash|Edit|Write|Skill"`, `"Bash|Edit|Write"`, 1)
	if legacy == string(want) {
		t.Fatal("fixture has no after-tool matcher to downgrade")
	}

	install := func(t *testing.T, settings string) (string, []Result) {
		dir := t.TempDir()
		path := filepath.Join(dir, ".claude", "settings.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(path)
		res2, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res2 {
			if r.Asset == "settings.json" && r.Status != StatusUnchanged {
				t.Errorf("second install settings.json: %s, want unchanged", r.Status)
			}
		}
		return string(got), res
	}

	got, _ := install(t, legacy)
	if got != string(want) {
		t.Errorf("legacy settings not upgraded byte for byte:\n%s", got)
	}

	// A third-party entry with the same matcher stays; ours moves.
	var doc map[string]any
	if err := json.Unmarshal([]byte(legacy), &doc); err != nil {
		t.Fatal(err)
	}
	ptu := doc["hooks"].(map[string]any)["PostToolUse"].([]any)
	doc["hooks"].(map[string]any)["PostToolUse"] = append(ptu, map[string]any{"matcher": "Bash|Edit|Write", "hooks": []any{map[string]any{"type": "command", "command": "echo mine"}}})
	raw, _ := json.MarshalIndent(doc, "", "  ")
	got, _ = install(t, string(raw))
	var s settingsHooks
	if err := json.Unmarshal([]byte(got), &s); err != nil {
		t.Fatal(err)
	}
	if !s.wired("PostToolUse", "Bash|Edit|Write|Skill", afterNotesScript) || !s.wired("PostToolUse", "Bash|Edit|Write", "echo mine") || s.wired("PostToolUse", "Bash|Edit|Write", afterNotesScript) {
		t.Errorf("third-party entry or ours wrong:\n%s", got)
	}

	// A matcher the person edited stays as it is.
	edited := strings.Replace(legacy, `"Bash|Edit|Write"`, `"Bash|Write"`, 1)
	got, _ = install(t, edited)
	if err := json.Unmarshal([]byte(got), &s); err != nil {
		t.Fatal(err)
	}
	if !s.wired("PostToolUse", "Bash|Write", afterNotesScript) || s.wired("PostToolUse", "Bash|Edit|Write|Skill", afterNotesScript) {
		t.Errorf("hand-edited matcher touched:\n%s", got)
	}
}

// runAfterNotesIsolated runs the after-tool script with PATH, HOME and cwd all
// in temp dirs, so no real cerne (or .cernerc above the package) is reachable.
// A non-empty fake is the body of a cerne placed first on PATH.
func runAfterNotesIsolated(t *testing.T, proj, payload, fake string) (out []byte, err error) {
	t.Helper()
	bin := t.TempDir()
	if fake != "" {
		if err := os.WriteFile(filepath.Join(bin, "cerne"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", filepath.Join(proj, ".claude", "hooks", afterNotesScript))
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + t.TempDir(), "CERNE_CACHE_DIR=" + t.TempDir(), "CERNE_CONFIG_DIR=" + t.TempDir()}
	cmd.Stdin = strings.NewReader(payload)
	return cmd.CombinedOutput()
}

// F-0667 crit. 5: the script is silent and never calls cerne when the switch
// is on, exits 0 silently when cerne fails, and when there is none.
func TestAfterNotesSkillFailOpen(t *testing.T) {
	proj := installedProject(t)
	payload := `{"session_id":"s","tool_name":"Skill","tool_input":{"skill":"x"}}`
	stdout, stderr, called := runAssetStdin(t, proj, afterNotesScript, payload, "CERNE_NO_AGENT_HOOKS=1")
	if stdout != "" || stderr != "" || called {
		t.Errorf("switch on: out %q err %q called %v", stdout, stderr, called)
	}
	if out, err := runAfterNotesIsolated(t, proj, payload, "#!/bin/sh\necho boom >&2\nexit 1\n"); err != nil || len(out) != 0 {
		t.Errorf("failing cerne: err %v out %q", err, out)
	}
	// Absent: the script also looks in the install dirs, so skip where a real
	// cerne lives there rather than run it.
	for _, d := range []string{"/opt/homebrew/bin/cerne", "/usr/local/bin/cerne"} {
		if _, err := os.Stat(d); err == nil {
			t.Skipf("%s exists: the absent-cerne half cannot be isolated", d)
		}
	}
	if out, err := runAfterNotesIsolated(t, proj, payload, ""); err != nil || len(out) != 0 {
		t.Errorf("no cerne: err %v out %q", err, out)
	}
}

// F-0667 crit. 1, 5: only the head of the payload decides, so a Bash call whose
// output or command carries the Skill text further in never starts cerne.
func TestAfterNotesSkillMatchesOnlyThePayloadHead(t *testing.T) {
	proj := installedProject(t)
	text := `"tool_name":"Skill"`
	// JSON escapes quotes inside strings, so only a structural key matches the glob.
	late := `{"session_id":"s","tool_name":"Bash","tool_input":{"command":"` + strings.Repeat("x", 4096) + `"},"tool_response":{` + text + `}}`
	early, _ := json.Marshal(map[string]any{"session_id": "s", "tool_name": "Bash", "tool_input": map[string]any{"command": "echo " + text}})
	for name, p := range map[string]string{"key past 2048 bytes": late, "text quoted in a command": string(early)} {
		if _, _, called := runAssetStdin(t, proj, afterNotesScript, p, "CURSOR_VERSION="); called {
			t.Errorf("%s: a Bash payload started cerne", name)
		}
	}
	// A big Skill payload whose tool_name is at the head still reaches cerne whole.
	big := `{"session_id":"s","tool_name":"Skill","tool_input":{"skill":"x","args":"` + strings.Repeat("y", 5000) + `"}}`
	if out, _, called := runAssetStdin(t, proj, afterNotesScript, big, "CURSOR_VERSION="); !called || strings.TrimSpace(out) != big {
		t.Errorf("a big Skill payload did not arrive whole (called=%v, %d bytes)", called, len(out))
	}
}

// countingReader serves n bytes of fill and counts what the script consumed.
type countingReader struct {
	left int
	read *int
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.left == 0 {
		return 0, io.EOF
	}
	n := min(len(p), c.left)
	for i := range p[:n] {
		p[i] = 'z'
	}
	c.left -= n
	*c.read += n
	return n, nil
}

// F-0667 crit. 1, 5: a Bash call with a multi-MB payload is decided on its
// head: the script leaves the rest of stdin unread and starts no cerne.
func TestAfterNotesBigBashPayloadIsNotSlurped(t *testing.T) {
	proj := installedProject(t)
	head := `{"session_id":"s","tool_name":"Bash","tool_input":{"command":"ls"},"tool_response":{"stdout":"`
	const total = 8 << 20
	for _, sh := range []string{"bash", "/bin/bash"} {
		bin := t.TempDir()
		logPath := filepath.Join(t.TempDir(), "calls")
		fake := "#!/bin/sh\necho \"$*\" >> " + logPath + "\ncat >/dev/null\n"
		if err := os.WriteFile(filepath.Join(bin, "cerne"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		var read int
		cmd := exec.Command(sh, filepath.Join(proj, ".claude", "hooks", afterNotesScript))
		cmd.Dir = t.TempDir()
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + t.TempDir(), "CERNE_CACHE_DIR=" + t.TempDir(), "CERNE_CONFIG_DIR=" + t.TempDir()}
		cmd.Stdin = io.MultiReader(strings.NewReader(head), &countingReader{left: total, read: &read})
		start := time.Now()
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		t.Logf("%s: %v, %d bytes consumed", sh, time.Since(start), read)
		if read > 1<<20 {
			t.Errorf("%s: the script consumed %d of %d bytes of a Bash payload", sh, read, total)
		}
		if _, err := os.Stat(logPath); err == nil {
			t.Errorf("%s: a Bash payload started cerne", sh)
		}
	}
}

// F-0667 crit. 1, 5: a Skill payload beyond the head reaches cerne whole, on
// bash 3.2 too, and one whose tool_name sits past 2048 bytes is still matched.
func TestAfterNotesSkillBeyondHeadReachesCerneWhole(t *testing.T) {
	proj := installedProject(t)
	big := `{"session_id":"s","tool_name":"Skill","tool_input":{"skill":"x","args":"` + strings.Repeat("y", 70000) + `"}}`
	late := `{"transcript_path":"` + strings.Repeat("p", 3000) + `","tool_name":"Skill","tool_input":{"skill":"x"}}`
	lateBash := `{"transcript_path":"` + strings.Repeat("p", 3000) + `","tool_name":"Bash","tool_input":{"command":"ls"}}`
	for name, c := range map[string]struct {
		p      string
		called bool
	}{"big": {big, true}, "late tool_name": {late, true}, "late Bash": {lateBash, false}} {
		out, _, called := runAssetStdin(t, proj, afterNotesScript, c.p, "CURSOR_VERSION=")
		if called != c.called || (c.called && strings.TrimSpace(out) != c.p) {
			t.Errorf("%s: called=%v, %d bytes back of %d", name, called, len(out), len(c.p))
		}
	}
}
