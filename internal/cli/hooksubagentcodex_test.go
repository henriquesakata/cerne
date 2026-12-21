package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/room"
)

// codexSubagentPayload is the SubagentStart payload codex-cli 0.169.0 sends:
// the parent's session_id, the child's agent_id.
func codexSubagentPayload(t *testing.T, sess, cwd string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"session_id": sess, "agent_id": "child-1", "agent_type": "default",
		"transcript_path": "", "turn_id": "t1", "cwd": cwd, "hook_event_name": "SubagentStart",
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// assertCodexRosterFree: the block promises no list it does not carry, and
// points to cerne work list once.
func assertCodexRosterFree(t *testing.T, ctx string) {
	t.Helper()
	for _, bad := range []string{"active work below", "ACTIVE WORK RIGHT NOW"} {
		if strings.Contains(ctx, bad) {
			t.Errorf("the block mentions %q though it lists no work:\n%s", bad, ctx)
		}
	}
	if n := strings.Count(ctx, "cerne work list"); n != 1 {
		t.Errorf("cerne work list is mentioned %d times, want once:\n%s", n, ctx)
	}
	if !strings.HasPrefix(ctx, "cerne project rules (subagent context") {
		t.Errorf("the block does not open with the rules line:\n%s", ctx)
	}
}

func codexSubagentContext(t *testing.T, payload string) string {
	t.Helper()
	out, err := execCerneStdin(t, payload, "hook", "subagent-context", "--format", "codex")
	if err != nil {
		t.Fatalf("subagent-context: %v\n%s", err, out)
	}
	if out == "" {
		return ""
	}
	var env sessionContext
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.HookSpecificOutput.HookEventName != "SubagentStart" {
		t.Fatalf("not a SubagentStart envelope: %v\n%s", err, out)
	}
	return env.HookSpecificOutput.AdditionalContext
}

// F-0661 crit. 1: the subagent gets the rules, its parent's task with the
// package command, and no roster of other work.
func TestHookSubagentContextCodex(t *testing.T) {
	boardOff(t)
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	newFeature(t, projDir, "Feature A", 1)
	seedInformingNotes(t, repoDir, "F-0001", 1)
	w := startBoundWork(t, projDir, repoDir, "sess-a", "Implementar a feature A", "--ref", "F-0001")

	ctx := codexSubagentContext(t, codexSubagentPayload(t, "sess-a", projDir))
	for _, want := range []string{
		hooks.SubagentRulesCodex(),
		"THIS SESSION'S TASK: F-0001 — Feature A [candidate] (bound through " + w + ")",
		"Task package: cerne context F-0001",
		"cerne work list",
	} {
		if !strings.Contains(ctx, want) {
			t.Errorf("context lacks %q:\n%s", want, ctx)
		}
	}
	assertCodexRosterFree(t, ctx)
	if strings.Contains(ctx, "[active]") {
		t.Fatalf("a roster entry reached the subagent:\n%s", ctx)
	}

	// What was said on the channel is peeked: the parent still gets it.
	seedChannel(t, repoDir, w, "build verde")
	if c := codexSubagentContext(t, codexSubagentPayload(t, "sess-a", projDir)); !strings.Contains(c, "build verde") {
		t.Errorf("channel message missing:\n%s", c)
	}
	if out, err := execCerneStdin(t, codexSubagentPayload(t, "sess-a", projDir), "hook", "channel", "--point", "session-start"); err != nil || !strings.Contains(out, "build verde") {
		t.Fatalf("the peek consumed the channel: %q, %v", out, err)
	}

	// A work whose refs hold no card (an epic, a note) says so truthfully.
	e := startBoundWork(t, projDir, repoDir, "sess-epic", "Estudar o épico", "--ref", "E-0001", "--ref", "N-0001")
	ctx = codexSubagentContext(t, codexSubagentPayload(t, "sess-epic", projDir))
	if want := "THIS SESSION'S WORK: " + e + " — Estudar o épico [active] (no card among its refs; details: cerne show " + e + ")"; !strings.Contains(ctx, want) {
		t.Errorf("context lacks %q:\n%s", want, ctx)
	}

	// A work with no card still names the work.
	b := startBoundWork(t, projDir, repoDir, "sess-nocard", "Investigar um erro")
	ctx = codexSubagentContext(t, codexSubagentPayload(t, "sess-nocard", projDir))
	if want := "THIS SESSION'S WORK: " + b + " — Investigar um erro [active]"; !strings.Contains(ctx, want) {
		t.Errorf("context lacks %q:\n%s", want, ctx)
	}
}

// F-0661 crit. 3: an unbound session gets the rules and no invented link;
// no project, or a payload that is no JSON, is silence.
func TestHookSubagentContextCodexUnbound(t *testing.T) {
	boardOff(t)
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	cacheDir := filepath.Dir(repoDir)

	before, _ := os.ReadDir(filepath.Join(cacheDir, "sessions"))
	ctx := codexSubagentContext(t, codexSubagentPayload(t, "sess-free", projDir))
	if !strings.Contains(ctx, hooks.SubagentRulesCodex()) || strings.Contains(ctx, "THIS SESSION'S") {
		t.Fatalf("unbound session context:\n%s", ctx)
	}
	assertCodexRosterFree(t, ctx)
	after, _ := os.ReadDir(filepath.Join(cacheDir, "sessions"))
	if len(after) != len(before) {
		t.Fatalf("the hook wrote under sessions/: %d -> %d", len(before), len(after))
	}
	if _, ok, _ := app.CurrentBinding(cacheDir, repoDir, "sess-free", "child-1"); ok {
		t.Fatal("the subagent was bound")
	}
	if out, err := execCerneStdin(t, codexSubagentPayload(t, "s", t.TempDir()), "hook", "subagent-context", "--format", "codex"); err != nil || out != "" {
		t.Fatalf("no project: %q, %v", out, err)
	}
	if out, err := execCerneStdin(t, "{not json", "hook", "subagent-context", "--format", "codex"); err != nil || out != "" {
		t.Fatalf("malformed payload: %q, %v", out, err)
	}
}

// F-0661 crit. 4: nothing of another session reaches the block, and approve /
// accept appear only in the rules' NEVER line.
func TestHookSubagentContextCodexKeepsToItsSession(t *testing.T) {
	boardOff(t)
	projDir, _, repoDir := setupProject(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	newFeature(t, projDir, "Feature A", 1)
	newFeature(t, projDir, "Feature B", 2)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer na A", "--ref", "F-0001")
	b := startBoundWork(t, projDir, repoDir, "sess-b", "TITULO-MARCADOR-B", "--ref", "F-0002")

	seedChannel(t, repoDir, b, "mensagem de b")
	ctx := codexSubagentContext(t, codexSubagentPayload(t, "sess-a", projDir))
	// What crosses: the pending channel message, as the parent would see it,
	// with its sender's W-. Nothing else of B: no work, card or title.
	if want := "cerne channel:\n#1 " + b + ": \"mensagem de b\""; !strings.Contains(ctx, want) {
		t.Errorf("the pending channel message is missing (%q):\n%s", want, ctx)
	}
	ctx = strings.Replace(ctx, b+": \"mensagem de b\"", "SENDER: \"mensagem de b\"", 1)
	for _, leak := range []string{b, "F-0002", "Feature B", "TITULO-MARCADOR-B"} {
		if strings.Contains(ctx, leak) {
			t.Errorf("another session's %q reached the subagent:\n%s", leak, ctx)
		}
	}
	rest := strings.ReplaceAll(ctx, hooks.SubagentRulesCodex(), "")
	if ids := regexp.MustCompile(`W-\d+`).FindAllString(rest, -1); len(ids) != 1 || ids[0] == b {
		t.Errorf("want only session A's W- id, got %v:\n%s", ids, ctx)
	}
	for _, word := range []string{"approve", "accept"} {
		if strings.Contains(rest, word) {
			t.Errorf("%q outside the rules' NEVER line:\n%s", word, rest)
		}
	}
}

// F-0661 crit. 4: Codex fires UserPromptSubmit inside a subagent with the
// parent's session_id; the child's prompt takes nothing of the parent's: not
// its card notices, its channel messages nor its prompt notes, and records no
// delivery.
func TestPromptNotesCodexSubagentLeavesParentNotices(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	const line = "F-0001: candidate → approved by local"
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	b := startBoundWork(t, projDir, repoDir, "sess-b", "Revisar a interface")
	seedChannel(t, repoDir, b, "build verde")
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Webhook do cliente retorna timeout após deploy", "b"}})
	seedCardNotice(t, repoDir, "sess-a", line)
	rooms := filepath.Join(filepath.Dir(repoDir), "rooms")
	before, _ := room.OpenChannel(rooms).Deliveries()

	if out, err := execCerneStdin(t, withAgent(promptJSON(t, "sess-a", projDir, promptSymptom), "child-1"), "hook", "prompt-notes"); err != nil || out != "" {
		t.Fatalf("a subagent's prompt took something of the parent's (%v):\n%s", err, out)
	}
	if after, _ := room.OpenChannel(rooms).Deliveries(); len(after) != len(before) {
		t.Fatalf("the subagent's prompt recorded a delivery: %d -> %d", len(before), len(after))
	}
	out, err := execCerneStdin(t, promptJSON(t, "sess-a", projDir, promptSymptom), "hook", "prompt-notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{line, "build verde", "N-0001"} {
		if !strings.Contains(out, want) {
			t.Errorf("the parent lost %q to the subagent:\n%s", want, out)
		}
	}
}
