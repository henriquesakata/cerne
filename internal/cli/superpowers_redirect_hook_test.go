package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHookWorkGateSuperpowersRedirect (F-0540 crit. 1): a new spec file under
// docs/superpowers/ is denied in the envelope of every provider, with the
// work gate off (the default) and on.
func TestHookWorkGateSuperpowersRedirect(t *testing.T) {
	projDir, _, _ := setupProject(t)
	spec := filepath.Join(projDir, "docs", "superpowers", "specs", "2026-12-01-x-design.md")
	patch := jsonString("*** Begin Patch\n*** Add File: docs/superpowers/specs/2026-12-01-x-design.md\n+hi\n*** End Patch\n")
	codexPatch := `{"command":` + jsonString("*** Begin Patch\n*** Add File: "+spec+"\n+hi\n*** End Patch\n") + `}`

	run := func(t *testing.T, format string) string {
		t.Helper()
		var stdin string
		switch format {
		case "copilot":
			stdin = copilotPayload("sess-sp", projDir, "PreToolUse", "Edit", patch, "")
		case "codex":
			stdin = copilotPayload("sess-sp", projDir, "PreToolUse", "apply_patch", codexPatch, "")
		default:
			stdin = hookJSON(t, "sess-sp", projDir, "Write", map[string]any{"file_path": spec}, nil)
		}
		out, err := execCerneStdin(t, stdin, "hook", "work-gate", "--format", format)
		if err != nil {
			t.Fatalf("%s: %v\n%s", format, err, out)
		}
		return out
	}
	for _, gate := range []string{"off", "on"} {
		if gate == "on" {
			enableWorkGate(t, projDir)
		}
		t.Setenv("GEMINI_SESSION_ID", "sess-sp")
		t.Setenv("GEMINI_CWD", projDir)
		for format, want := range map[string]string{
			"claude":  `"permissionDecision":"deny"`,
			"codex":   `"permissionDecision":"deny"`,
			"cursor":  `"permission":"deny"`,
			"gemini":  `"decision":"deny"`,
			"copilot": `"permissionDecision":"deny"`,
		} {
			out := run(t, format)
			if !strings.Contains(out, want) || !strings.Contains(out, "cerne feature new") {
				t.Errorf("gate %s, %s: want %s and the cerne path:\n%s", gate, format, want, out)
			}
		}
	}
}

// TestHookWorkGateSuperpowersPasses (F-0540 crit. 3, 4, 5): an existing file,
// a path only quoted in the content, a broken payload, CERNE_NO_AGENT_HOOKS and
// a directory without .cernerc all pass silently.
func TestHookWorkGateSuperpowersPasses(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newSpec := filepath.Join(projDir, "docs", "superpowers", "specs", "x.md")
	old := filepath.Join(projDir, "docs", "superpowers", "plans", "old.md")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	bare := t.TempDir()
	cases := map[string]string{
		"existing file (crit. 3)": hookJSON(t, "s", projDir, "Edit", map[string]any{"file_path": old}, nil),
		// F-0540 crit. 4
		"path only in content (crit. 4)": hookJSON(t, "s", projDir, "Write",
			map[string]any{"file_path": filepath.Join(projDir, "notes.md"), "content": "see " + newSpec}, nil),
		// F-0540 crit. 4
		"apply_patch body line that quotes a header (crit. 4)": copilotPayload("s", projDir, "PreToolUse", "apply_patch",
			`{"command":`+jsonString("*** Begin Patch\n*** Add File: notes.md\n+*** Add File: docs/superpowers/specs/x.md\n*** End Patch\n")+`}`, ""),
		// F-0540 crit. 5
		"no file_path": hookJSON(t, "s", projDir, "Write", map[string]any{"content": "x"}, nil),
		// F-0540 crit. 5
		"non-string file_path":     hookJSON(t, "s", projDir, "Write", map[string]any{"file_path": 42}, nil),
		"broken payload (crit. 5)": "garbage{",
		"no .cernerc (crit. 5)": hookJSON(t, "s", bare, "Write",
			map[string]any{"file_path": filepath.Join(bare, "docs", "superpowers", "specs", "x.md")}, nil),
	}
	for name, stdin := range cases {
		out, err := execCerneStdin(t, stdin, "hook", "work-gate")
		if err != nil || strings.TrimSpace(out) != "" {
			t.Errorf("%s: want silent allow, got %v\n%s", name, err, out)
		}
	}
	t.Setenv("CERNE_NO_AGENT_HOOKS", "1") // F-0540 crit. 5
	out, err := execCerneStdin(t, hookJSON(t, "s", projDir, "Write", map[string]any{"file_path": newSpec}, nil), "hook", "work-gate")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("CERNE_NO_AGENT_HOOKS: want silent allow, got %v\n%s", err, out)
	}
}
