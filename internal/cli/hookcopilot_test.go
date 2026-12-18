package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// decodeTop parses a hook answer and fails when it is not one JSON object.
func decodeTop(t *testing.T, out string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &m); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, out)
	}
	return m
}

// TestHookWorkGateFormatCopilot (F-0444 crit. 1): the deny rides the top-level
// permissionDecision of Copilot's PreToolUse; the path may arrive as `path`.
func TestHookWorkGateFormatCopilot(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir)
	file := filepath.Join(projDir, "internal", "a.go")

	for name, input := range map[string]map[string]any{
		"file_path": {"file_path": file},
		"path":      {"path": file},
	} {
		out, err := execCerneStdin(t, hookJSON(t, "sess-cp", projDir, "Edit", input, nil), "hook", "work-gate", "--format", "copilot")
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		m := decodeTop(t, out)
		if m["permissionDecision"] != "deny" || !strings.Contains(m["permissionDecisionReason"].(string), "cerne work start") {
			t.Fatalf("%s: deny envelope wrong:\n%s", name, out)
		}
		if _, nested := m["hookSpecificOutput"]; nested {
			t.Fatalf("%s: copilot deny must be top-level:\n%s", name, out)
		}
	}

	// A bound session passes silently.
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-cp", "W-0001"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerneStdin(t, hookJSON(t, "sess-cp", projDir, "Edit", map[string]any{"path": file}, nil), "hook", "work-gate", "--format", "copilot")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("bound session must be silent: %v\n%s", err, out)
	}
}

// TestHookSessionContextFormatCopilot: the board is top-level additionalContext.
func TestHookSessionContextFormatCopilot(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out, err := execCerneStdin(t, sessionPayload("sess-cp", projDir, ""), "hook", "session-context", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	m := decodeTop(t, out)
	text, _ := m["additionalContext"].(string)
	if !strings.Contains(text, "ACTIVE WORK RIGHT NOW") {
		t.Fatalf("board missing from additionalContext:\n%s", out)
	}
	if _, nested := m["hookSpecificOutput"]; nested {
		t.Fatalf("copilot context must be top-level:\n%s", out)
	}
}

// TestHookProvenanceFormatCopilot: the PostToolUse reminder is top-level too.
func TestHookProvenanceFormatCopilot(t *testing.T) {
	projDir, _, _ := setupProject(t)
	stdin := hookJSON(t, "s", projDir, "Bash",
		map[string]any{"command": "cerne feature complete F-0001"}, map[string]any{"stdout": "ok"})
	out, err := execCerneStdin(t, stdin, "hook", "provenance", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	m := decodeTop(t, out)
	if text, _ := m["additionalContext"].(string); !strings.Contains(text, "cerne provenance") {
		t.Fatalf("reminder missing:\n%s", out)
	}
}

// Payloads below are what Copilot CLI 1.0.112 sent in the F-0444 probe: file
// creation is tool "Edit" whose tool_input is the apply_patch text itself, and
// PostToolUse carries tool_result, not tool_response.
func copilotPayload(sess, cwd, event, tool, toolInput, extra string) string {
	return `{"hook_event_name":"` + event + `","session_id":"` + sess + `","timestamp":"2026-11-16T17:48:42.443Z","cwd":` + jsonString(cwd) +
		`,"tool_use_id":"call_x","tool_name":"` + tool + `","tool_input":` + toolInput + extra + `}`
}

// TestHookWorkGateCopilotPatchPayload: a patch-text tool_input names its files
// in "*** Add/Update File:" lines; the gate denies an unbound session for them.
func TestHookWorkGateCopilotPatchPayload(t *testing.T) {
	projDir, _, _ := setupProject(t)
	enableWorkGate(t, projDir)
	patch := jsonString("*** Begin Patch\n*** Add File: internal/a.go\n+hi\n*** End Patch\n")
	out, err := execCerneStdin(t, copilotPayload("sess-p", projDir, "PreToolUse", "Edit", patch, ""), "hook", "work-gate", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeTop(t, out); m["permissionDecision"] != "deny" {
		t.Fatalf("patch edit of a project file not denied:\n%s", out)
	}

	// A patch touching only an allowed path passes.
	docs := jsonString("*** Begin Patch\n*** Update File: .docs/n.md\n@@\n-a\n+b\n*** End Patch\n")
	out, err = execCerneStdin(t, copilotPayload("sess-p", projDir, "PreToolUse", "Edit", docs, ""), "hook", "work-gate", "--format", "copilot")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf(".docs patch must pass silently: %v\n%s", err, out)
	}
}

// TestHookBindWorkCopilotToolResult: the minted W- id is read from
// tool_result.text_result_for_llm.
func TestHookBindWorkCopilotToolResult(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	cmdJSON := `{"command":"cerne work start \"Investigar erro X\"","description":"x"}`
	res := `,"tool_result":{"result_type":"success","text_result_for_llm":"W-0001 created (active) — Investigar erro X (actor: agent)\n<shellId: 0 completed with exit code 0>"}`
	if out, err := execCerneStdin(t, copilotPayload("sess-cp-bind", projDir, "PostToolUse", "Bash", cmdJSON, res), "hook", "bind-work", "--format", "copilot"); err != nil {
		t.Fatalf("bind-work: %v\n%s", err, out)
	}
	if id, ok, err := app.CurrentBinding(filepath.Dir(repoDir), repoDir, "sess-cp-bind", ""); err != nil || !ok || id != "W-0001" {
		t.Fatalf("session not bound: (%q, %v, %v)", id, ok, err)
	}
}

// TestHookSessionContextCopilotStale (F-0444 crit. 5): a Copilot session start
// runs the F-0405 check over the Copilot files, so a divergent hooks file is
// flagged in the context the agent receives.
func TestHookSessionContextCopilotStale(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if err := os.MkdirAll(filepath.Join(projDir, ".github", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".github", "hooks", "cerne.json"), []byte(`{"version":1,"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerneStdin(t, sessionPayload("sess-st", projDir, ""), "hook", "session-context", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	text, _ := decodeTop(t, out)["additionalContext"].(string)
	if !strings.Contains(text, "out of date with this cerne build") {
		t.Fatalf("stale copilot file not flagged:\n%s", text)
	}
}

func gateCopilot(t *testing.T, projDir, cwd, toolInput string) string {
	t.Helper()
	out, err := execCerneStdin(t, copilotPayload("sess-g", cwd, "PreToolUse", "Edit", toolInput, ""), "hook", "work-gate", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func denied(t *testing.T, out string) bool {
	t.Helper()
	if strings.TrimSpace(out) == "" {
		return false
	}
	return decodeTop(t, out)["permissionDecision"] == "deny"
}

// TestHookWorkGateCopilotPatchShapes (F-0444 critic items 4/5): every file a
// patch names is gated — Move to, Delete, any one of several — paths resolve
// against the project, never stay relative, and a patch we cannot parse fails
// open.
func TestHookWorkGateCopilotPatchShapes(t *testing.T) {
	projDir, _, _ := setupProject(t)
	enableWorkGate(t, projDir, "docs/**")
	patch := func(lines ...string) string {
		return jsonString("*** Begin Patch\n" + strings.Join(lines, "\n") + "\n*** End Patch\n")
	}
	outside := filepath.Join(t.TempDir(), "x.go")
	for name, tc := range map[string]struct {
		input string
		deny  bool
	}{
		"move into a gated path":       {patch("*** Update File: docs/a.md", "*** Move to: internal/a.go", "@@", "-a", "+b"), true},
		"move out of gated, to docs":   {patch("*** Update File: internal/a.go", "*** Move to: docs/a.md", "@@", "-a", "+b"), true},
		"delete":                       {patch("*** Delete File: internal/a.go"), true},
		"multi-file, one denied":       {patch("*** Update File: docs/a.md", "@@", "-a", "+b", "*** Add File: internal/b.go", "+x"), true},
		"multi-file, all allowed":      {patch("*** Update File: docs/a.md", "@@", "-a", "+b", "*** Add File: .docs/n.md", "+x"), false},
		"dot-dot traversal inside":     {patch("*** Add File: docs/../internal/a.go", "+x"), true},
		"dot-dot escaping the project": {patch("*** Add File: ../outside.go", "+x"), false},
		"absolute path outside":        {patch("*** Add File: "+outside, "+x"), false},
		"unparseable patch":            {jsonString("this is not a patch"), false},
		"object path, gated":           {`{"path":"internal/a.go"}`, true},
	} {
		if got := denied(t, gateCopilot(t, projDir, projDir, tc.input)); got != tc.deny {
			t.Errorf("%s: deny=%v, want %v", name, got, tc.deny)
		}
	}

	// A relative path with no cwd in the payload resolves against
	// COPILOT_PROJECT_DIR, then the process cwd — never stays relative.
	rel := patch("*** Add File: internal/a.go", "+x")
	t.Setenv("COPILOT_PROJECT_DIR", projDir)
	if !denied(t, gateCopilot(t, projDir, "", rel)) {
		t.Error("empty cwd + COPILOT_PROJECT_DIR: relative path not gated")
	}
	t.Setenv("COPILOT_PROJECT_DIR", "")
	t.Chdir(projDir)
	if !denied(t, gateCopilot(t, projDir, "", rel)) {
		t.Error("empty cwd + process cwd: relative path not gated")
	}
}

// TestHookBindWorkCopilotFailureSignal (F-0444 critic item 10): probed on
// Copilot CLI 1.0.112, a failing shell command still has result_type "success"
// and says its status as "<shellId: 0 completed with exit code 3>" in
// text_result_for_llm. A refused `work start` (no "Error" word in its text)
// must not trigger the unbound warning; a run that exited 0 without the minted
// id still does.
func TestHookBindWorkCopilotFailureSignal(t *testing.T) {
	projDir, _, _ := setupProject(t)
	// F-0642: the warning needs an orphan of this machine to point at.
	if _, err := execCerne(t, "work", "start", "x orfao", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	cmdJSON := `{"command":"cerne work start \"x y z\"","description":"x","mode":"sync","initial_wait":30}`
	result := func(rt, text string) string {
		return `,"tool_result":{"result_type":` + jsonString(rt) + `,"text_result_for_llm":` + jsonString(text) + `}`
	}
	run := func(extra string) string {
		out, err := execCerneStdin(t, copilotPayload("sess-f", projDir, "PostToolUse", "Bash", cmdJSON, extra), "hook", "bind-work", "--format", "copilot")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := run(result("success", "cerne: refused, a similar work is already active\n<shellId: 0 completed with exit code 1>")); strings.TrimSpace(out) != "" {
		t.Errorf("failed start (exit code 1) warned as unbound:\n%s", out)
	}
	if out := run(result("failure", "tool failed")); strings.TrimSpace(out) != "" {
		t.Errorf("failed tool result warned as unbound:\n%s", out)
	}
	if out := run(result("success", "ok\n<shellId: 0 completed with exit code 0>")); !strings.Contains(out, "NOT bound") {
		t.Errorf("a clean run with no minted id must still warn:\n%s", out)
	}
}

// TestStaleSyncKeepsOtherProviders (F-0444 critic item 9): when a Copilot copy
// is stale, the sync_skills rewrite covers every detected provider PLUS
// Copilot — not Copilot alone.
func TestStaleSyncKeepsOtherProviders(t *testing.T) {
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".github", "skills"), 0o755); err != nil { // detects copilot
		t.Fatal(err)
	}
	if _, err := skills.Install(proj, hooks.DetectProviders(proj)...); err != nil {
		t.Fatal(err)
	}
	stale := []string{
		filepath.Join(".cursor", "skills", "cerne-authoring", "SKILL.md"),
		filepath.Join(".claude", "skills", "cerne-authoring", "SKILL.md"),
	}
	// Copilot shares .claude/skills here (F-0630): the write below is its copy.
	for _, p := range stale {
		if err := os.WriteFile(filepath.Join(proj, p), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, ".claude", "skills", "cerne-authoring", "SKILL.md"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := staleManagedNotice(proj, true); !strings.Contains(out, "updated canonical skill") {
		t.Fatalf("no sync happened:\n%s", out)
	}
	for _, p := range stale {
		if b, _ := os.ReadFile(filepath.Join(proj, p)); string(b) == "old" {
			t.Errorf("%s left stale by the sync", p)
		}
	}
}

// F-0630 crit. 7: with Claude Code connected Copilot reads .claude/skills, so
// the session notice names a missing skill there, and still leaves out the
// Claude Code hook scripts.
func TestCopilotStaleNoticeKeepsSharedSkillNames(t *testing.T) {
	proj := t.TempDir()
	if _, err := hooks.Install(proj, hooks.ProviderClaude, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if _, err := skills.Install(proj, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(proj, ".claude", "skills", "cerne-authoring")); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(proj, ".claude", "hooks", "cerne-register-reminder.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n# edited\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := copilotStaleNotice(proj)
	if !strings.Contains(out, "cerne-authoring") {
		t.Errorf("the missing shared skill is not named:\n%s", out)
	}
	if strings.Contains(out, "cerne-register-reminder") {
		t.Errorf("a Claude Code script leaked into the Copilot notice:\n%s", out)
	}
}
