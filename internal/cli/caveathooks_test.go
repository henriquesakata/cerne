package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

const caveatGist = "Do not run sync-realm apply from main until MR 42 merges."

// caveatProject has a note and an active caveat on the same bash: trigger,
// plus an edit: trigger on the caveat, created through the CLI so the index
// is the one a real caveat new leaves behind.
func caveatProject(t *testing.T) (projDir, repoDir, until string) {
	t.Helper()
	projDir, repoDir = toolNotesProject(t, []string{"Realm sync rules", "bash:sync-realm", "edit:infra/auth/**"})
	until = inDays(7)
	caveatNew(t, projDir, "Production realm ahead of main", "--gist", caveatGist, "--until", until,
		"--when", "bash:sync-realm", "--when", "edit:infra/auth/**")
	noSSH(t)
	return projDir, repoDir, until
}

// saveOverdueCaveat writes an active caveat whose review date passed — the CLI
// refuses such a date, so it goes straight to the clone, uncommitted: the
// next CLI write resets it away — and rebuilds the project's index.
func saveOverdueCaveat(t *testing.T, repoDir, id string, when ...string) string {
	t.Helper()
	until := inDays(-2)
	now := time.Now().UTC()
	if err := store.SaveCaveat(repoDir, store.Caveat{ID: id, Title: "Old freeze", Gist: "Schema frozen.", Until: until, When: when, State: domain.CaveatActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := index.Rebuild(repoDir, filepath.Join(filepath.Dir(repoDir), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	return until
}

// F-0699 crit. 5: the session board, the other harnesses' session context and
// a subagent get the caveats block before the active work; an overdue one is
// marked; without an active caveat there is no block.
func TestSessionBoardCaveats(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-w", "Mexer no realm")
	if out := sessionStartBoard(t, projDir); strings.Contains(out, "Caveats") {
		t.Fatalf("no caveat, yet a block:\n%s", out)
	}
	until := inDays(7)
	caveatNew(t, projDir, "Production realm ahead of main", "--gist", caveatGist, "--until", until)
	caveatNew(t, projDir, "Closed one", "--gist", "gone", "--until", until)
	if _, err := execCerne(t, "caveat", "done", "CV-0002", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	// Last: a CLI write resets the clone to its last commit.
	old := saveOverdueCaveat(t, repoDir, "CV-0003")
	block := "## Caveats\n\n- CV-0001 until " + until + " — " + caveatGist + "\n- CV-0003 OVERDUE since " + old + " — Schema frozen. (close or extend)\n"

	board := sessionStartBoard(t, projDir)
	i, j := strings.Index(board, block), strings.Index(board, "## In progress")
	if i < 0 || j < 0 || i > j || strings.Contains(board, "CV-0002") {
		t.Fatalf("session board:\n%s", board)
	}
	for _, format := range []string{"codex", "cursor", "gemini", "copilot", "droid"} {
		out, err := execCerneStdin(t, sessionStartJSON(t, "sess-"+format, projDir), "hook", "session-context", "--format", format)
		if err != nil {
			t.Fatal(err)
		}
		i, j := strings.Index(out, "## Caveats"), strings.Index(out, "ACTIVE WORK RIGHT NOW")
		if i < 0 || j < 0 || i > j || !strings.Contains(out, "CV-0003 OVERDUE since "+old) {
			t.Fatalf("%s session context:\n%s", format, out)
		}
	}
	out, err := execCerneStdin(t, sessionStartJSON(t, "sess-sub", projDir), "hook", "channel", "--point", "subagent")
	if err != nil || !strings.HasPrefix(out, block) {
		t.Fatalf("subagent: %v\n%s", err, out)
	}
}

// F-0699 crit. 7: before a matching command the caveat line comes first, in
// the notes' block, never with a decision, once per session; a command that
// does not match gets nothing; a closed caveat no longer shows; the notes
// switch does not silence it.
func TestHookToolNotesCaveatBefore(t *testing.T) {
	projDir, repoDir, until := caveatProject(t)
	want := "cerne caveats:\n- CV-0001 until " + until + " — " + caveatGist + "\n\ncerne notes on `sync-realm`:\n- N-0001 — Realm sync rules"
	for _, format := range []string{"claude", "codex"} {
		sess := "sess-cv-" + format
		out, err := execCerneStdin(t, bashJSON(t, sess, projDir, "./tools/sync-realm apply"), "hook", "tool-notes", "--format", format)
		if err != nil {
			t.Fatal(err)
		}
		if ctx := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext; ctx != want {
			t.Fatalf("%s block:\n%s", format, ctx)
		}
		if strings.Contains(out, "permissionDecision") {
			t.Fatalf("%s: a caveat must never decide:\n%s", format, out)
		}
		if out, err := execCerneStdin(t, bashJSON(t, sess, projDir, "./tools/sync-realm apply"), "hook", "tool-notes", "--format", format); err != nil || out != "" {
			t.Fatalf("%s second call: %v %q", format, err, out)
		}
		if out, err := execCerneStdin(t, bashJSON(t, sess+"-b", projDir, "git status"), "hook", "tool-notes", "--format", format); err != nil || out != "" {
			t.Fatalf("%s git status: %v %q", format, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(mustRead(t, filepath.Join(projDir, ".cernerc")), []byte("\n[hooks]\nnotes_on_bash = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _ := execCerneStdin(t, bashJSON(t, "sess-off", projDir, "sync-realm apply"), "hook", "tool-notes")
	if ctx := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext; ctx != "cerne caveats:\n- CV-0001 until "+until+" — "+caveatGist {
		t.Fatalf("notes off:\n%s", ctx)
	}
	if _, err := execCerne(t, "caveat", "done", "CV-0001", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerneStdin(t, bashJSON(t, "sess-after-done", projDir, "sync-realm apply"), "hook", "tool-notes"); err != nil || out != "" {
		t.Fatalf("after done: %v %q", err, out)
	}
	// Fail-open (crit. 13): no index is silence and exit 0.
	if err := os.Remove(filepath.Join(filepath.Dir(repoDir), "index.db")); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerneStdin(t, bashJSON(t, "sess-noindex", projDir, "sync-realm apply"), "hook", "tool-notes"); err != nil || out != "" {
		t.Fatalf("no index: %v %q", err, out)
	}
}

// F-0699 crit. 8: on an allowed edit the caveat line leads the work gate's
// block; the gate's decision is the same with and without the caveat.
func TestNotesOnEditCaveat(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	enableWorkGate(t, projDir)
	deny := editJSON(t, "sess-unbound", projDir, "infra/auth/realm.json")
	before, err := execCerneStdin(t, deny, "hook", "work-gate")
	if err != nil || !strings.Contains(before, `"permissionDecision":"deny"`) {
		t.Fatalf("deny before: %v\n%s", err, before)
	}
	startBoundWork(t, projDir, repoDir, "sess-bound", "Mexer no realm")
	allowBefore, err := execCerneStdin(t, editJSON(t, "sess-bound", projDir, "infra/auth/realm.json"), "hook", "work-gate")
	if err != nil || strings.Contains(allowBefore, "permissionDecision") {
		t.Fatalf("allow before: %v\n%s", err, allowBefore)
	}

	until := inDays(7)
	caveatNew(t, projDir, "Production realm ahead of main", "--gist", caveatGist, "--until", until, "--when", "edit:infra/auth/**")
	if after, err := execCerneStdin(t, deny, "hook", "work-gate"); err != nil || after != before {
		t.Fatalf("deny changed:\nbefore %s\nafter  %s", before, after)
	}
	out, err := execCerneStdin(t, editJSON(t, "sess-bound", projDir, "infra/auth/realm.json"), "hook", "work-gate")
	if err != nil || strings.Contains(out, "permissionDecision") {
		t.Fatalf("allow after: %v\n%s", err, out)
	}
	if ctx := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext; ctx != "cerne caveats:\n- CV-0001 until "+until+" — "+caveatGist {
		t.Fatalf("allowed edit block:\n%s", ctx)
	}
	if out, _ := execCerneStdin(t, editJSON(t, "sess-bound", projDir, "infra/other.tf"), "hook", "work-gate"); out != "" {
		t.Fatalf("unmatched edit: %q", out)
	}
	// The notes switch for edits does not silence a caveat either.
	startBoundWork(t, projDir, repoDir, "sess-off", "Revisar o deploy")
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(mustRead(t, filepath.Join(projDir, ".cernerc")), []byte("\n[hooks]\nnotes_on_edit = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = execCerneStdin(t, editJSON(t, "sess-off", projDir, "infra/auth/realm.json"), "hook", "work-gate")
	if err != nil || !strings.Contains(out, "CV-0001 until "+until) {
		t.Fatalf("notes_on_edit off silenced the caveat: %v\n%s", err, out)
	}
}

// F-0699 crit. 5: a caveat alone, with no work and no handoff, still opens
// the session board.
func TestSessionBoardCaveatOnly(t *testing.T) {
	projDir, _, _ := setupProject(t)
	caveatNew(t, projDir, "Realm freeze", "--gist", caveatGist, "--until", inDays(7))
	if out := sessionStartBoard(t, projDir); !strings.Contains(out, "## Caveats\n\n- CV-0001 until ") {
		t.Fatalf("caveat-only board:\n%s", out)
	}
}

// F-0699 crit. 9: the harnesses that take context only after the tool get the
// caveat line by the notes' path, with the notes' suffix, in their envelope.
func TestHookToolNotesAfterCaveat(t *testing.T) {
	projDir, _, until := caveatProject(t)
	line := "- CV-0001 until " + until + " — " + caveatGist
	cmdBlock := "cerne caveats (the command already ran):\n" + line + "\n\ncerne notes on `sync-realm` (the command already ran):\n- N-0001 — Realm sync rules"
	editBlock := "cerne caveats (after this edit):\n" + line + "\n\ncerne notes on infra/auth/realm.json (after this edit):\n- N-0001 — Realm sync rules"

	shell := cursorFixture(t, "post-tool-use-terminals-cwd.json", projDir)
	shell["tool_input"] = map[string]any{"command": "./tools/sync-realm apply", "cwd": projDir}
	out, err := execCerneStdin(t, payloadString(t, shell), "hook", "tool-notes", "--after")
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeTop(t, out); m["additional_context"] != cmdBlock {
		t.Fatalf("cursor:\n%s", out)
	}

	for _, tc := range []struct{ sess, tool, want string }{
		{"sess-gem-1", "run_shell_command", cmdBlock},
		{"sess-gem-2", "write_file", editBlock},
	} {
		input := map[string]any{"command": "./tools/sync-realm apply"}
		if tc.tool == "write_file" {
			input = map[string]any{"file_path": filepath.Join(projDir, "infra", "auth", "realm.json"), "content": "x"}
		}
		out, err := execCerneStdin(t, hookJSON(t, tc.sess, projDir, tc.tool, input, map[string]any{"llmContent": "ok"}), "hook", "tool-notes", "--after", "--format", "gemini")
		if err != nil {
			t.Fatal(err)
		}
		if c := channelEnvelope(t, out); c.HookSpecificOutput.HookEventName != "AfterTool" || c.HookSpecificOutput.AdditionalContext != tc.want {
			t.Fatalf("gemini %s:\n%s", tc.tool, out)
		}
	}

	res := `,"tool_result":{"result_type":"success","text_result_for_llm":"ok"}`
	out, err = execCerneStdin(t, copilotPayload("sess-cop-cv", projDir, "PostToolUse", "Bash", `{"command":"./tools/sync-realm apply"}`, res), "hook", "tool-notes", "--after", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	if m := decodeTop(t, out); m["additionalContext"] != cmdBlock {
		t.Fatalf("copilot:\n%s", out)
	}

	out, err = execCerneStdin(t, hookJSON(t, "sess-droid-cv", projDir, "Execute", map[string]any{"command": "./tools/sync-realm apply"}, map[string]any{"stdout": ""}), "hook", "tool-notes", "--after", "--format", "droid")
	if err != nil {
		t.Fatal(err)
	}
	if c := channelEnvelope(t, out); c.HookSpecificOutput.HookEventName != "PostToolUse" || c.HookSpecificOutput.AdditionalContext != cmdBlock {
		t.Fatalf("droid:\n%s", out)
	}
}

// F-0699 crit. 10: 'cerne next' lists the active caveats as an action, the
// overdue one with the two commands that close or extend it, and not again
// under DEBTS; the JSON carries them too.
func TestNextOverdueCaveat(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	until := inDays(7)
	caveatNew(t, projDir, "Production realm ahead of main", "--gist", caveatGist, "--until", until)
	late := saveOverdueCaveat(t, repoDir, "CV-0002")
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	for _, want := range []string{
		"CAVEATS (2)",
		"CV-0001 until " + until + " — " + caveatGist,
		"CV-0002 OVERDUE since " + late,
		"cerne caveat done CV-0002",
		"cerne caveat extend CV-0002 --until",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("next lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, lint.RuleOverdueCaveat) {
		t.Errorf("overdue caveat listed twice (DEBTS):\n%s", out)
	}
	if strings.Contains(out, "cerne caveat done CV-0001") {
		t.Errorf("a caveat in date got the close commands:\n%s", out)
	}
	js, err := execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v", err)
	}
	var q struct {
		Caveats []struct {
			ID      string `json:"id"`
			Overdue bool   `json:"overdue"`
		} `json:"caveats"`
	}
	if err := json.Unmarshal([]byte(js), &q); err != nil {
		t.Fatalf("json: %v\n%s", err, js)
	}
	if len(q.Caveats) != 2 || q.Caveats[0].Overdue || !q.Caveats[1].Overdue {
		t.Fatalf("caveats = %+v, want CV-0001 in date and CV-0002 overdue", q.Caveats)
	}
}
