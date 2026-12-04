package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0569 crit. 2: a Droid session start exports CERNE_SESSION and
// CERNE_ACTOR=agent through CLAUDE_ENV_FILE, the only way Droid documents into
// its shell; sourced, the actor makes the human approve refuse.
func TestHookSessionContextDroidExportsAgentActor(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CERNE_PLUGIN", "")
	env := filepath.Join(t.TempDir(), "env.sh")
	t.Setenv("CLAUDE_ENV_FILE", env)

	out, err := execCerneStdin(t, sessionPayload("sess-droid", projDir, "startup"), "hook", "session-context", "--format", "droid")
	if err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	c := channelEnvelope(t, out)
	if c.HookSpecificOutput.HookEventName != "SessionStart" || !strings.Contains(c.HookSpecificOutput.AdditionalContext, "ACTIVE WORK RIGHT NOW") {
		t.Fatalf("board not in Claude's SessionStart envelope:\n%s", out)
	}
	got, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	if want := "export CERNE_SESSION=sess-droid\nexport CERNE_ACTOR=agent\n"; string(got) != want {
		t.Fatalf("env file = %q, want %q", got, want)
	}

	// Claude Code outside the plugin keeps its actor from settings.json: no line.
	claudeEnv := filepath.Join(t.TempDir(), "env.sh")
	t.Setenv("CLAUDE_ENV_FILE", claudeEnv)
	if out, err := execCerneStdin(t, sessionPayload("sess-claude", projDir, "startup"), "hook", "session-context"); err != nil {
		t.Fatalf("claude session-context: %v\n%s", err, out)
	}
	if raw, _ := os.ReadFile(claudeEnv); strings.Contains(string(raw), "CERNE_ACTOR") {
		t.Fatalf("claude format exported the actor: %q", raw)
	}

	id := newFeature(t, projDir, "Feature A", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real descrito aqui."))
	commitBackend(t, repoDir)
	t.Setenv("CERNE_ACTOR", "agent") // what the sourced env file sets
	if _, err := execCerne(t, "feature", "approve", id, "--dir", projDir); err == nil || !strings.Contains(err.Error(), "human") {
		t.Fatalf("approve from a Droid session = %v, want the human-gate refusal", err)
	}
	if f, _ := store.LoadFeature(repoDir, id); f.State != domain.StateCandidate {
		t.Fatalf("state after refused approve = %s, want candidate", f.State)
	}
}

// F-0569 crit. 3: the gate denies Droid's Edit, Create and an ApplyPatch over
// two files without active work, in Claude's PreToolUse envelope, and lets a
// bound session through.
func TestHookWorkGateFormatDroid(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir)
	file := filepath.Join(projDir, "internal", "a.go")
	patch := "*** Begin Patch\n*** Update File: internal/a.go\n@@\n-a\n+b\n*** Add File: internal/b.go\n+hi\n*** End Patch\n"

	calls := []struct {
		tool  string
		input map[string]any
	}{
		{"Edit", map[string]any{"file_path": file, "old_str": "a", "new_str": "b"}},
		{"Create", map[string]any{"file_path": file, "content": "x"}},
		{"ApplyPatch", map[string]any{"input": patch}},
	}
	for _, c := range calls {
		out, err := execCerneStdin(t, hookJSON(t, "sess-droid", projDir, c.tool, c.input, nil), "hook", "work-gate", "--format", "droid")
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.tool, err, out)
		}
		m := decodeTop(t, out)
		hso, _ := m["hookSpecificOutput"].(map[string]any)
		if hso["permissionDecision"] != "deny" || !strings.Contains(hso["permissionDecisionReason"].(string), "cerne work start") {
			t.Fatalf("%s: not denied in Claude's envelope:\n%s", c.tool, out)
		}
	}

	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-droid", "W-0001"); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		out, err := execCerneStdin(t, hookJSON(t, "sess-droid", projDir, c.tool, c.input, nil), "hook", "work-gate", "--format", "droid")
		if err != nil || strings.TrimSpace(out) != "" {
			t.Fatalf("%s: bound session must pass silently: %v\n%s", c.tool, err, out)
		}
	}
}

// F-0569 crit. 1: the notes after a tool reach Droid on PostToolUse, in
// Claude's envelope; before the tool Droid's model would never see them.
func TestHookToolNotesAfterDroid(t *testing.T) {
	projDir, _ := afterProject(t)
	for _, tc := range []struct {
		tool  string
		input map[string]any
		want  string
	}{
		{"Execute", map[string]any{"command": "git tag v1"}, afterCmdHeader},
		{"Create", map[string]any{"file_path": filepath.Join(projDir, "ui", "dist", "index.html"), "content": "x"}, afterEditHeader},
	} {
		in := hookJSON(t, "sess-droid", projDir, tc.tool, tc.input, map[string]any{"output": "ok"})
		out, err := execCerneStdin(t, in, "hook", "tool-notes", "--after", "--format", "droid")
		if err != nil {
			t.Fatal(err)
		}
		c := channelEnvelope(t, out)
		if c.HookSpecificOutput.HookEventName != "PostToolUse" || c.HookSpecificOutput.AdditionalContext != tc.want {
			t.Fatalf("droid %s:\n%s", tc.tool, out)
		}
	}
	if !toolNotesEmits(true, "droid", false, false) || toolNotesEmits(false, "droid", false, false) {
		t.Fatal("droid takes the notes after the tool only")
	}
}
