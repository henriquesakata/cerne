package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// readHookLog returns the lines of hooklog.ndjson in the cache, raw and parsed.
func readHookLog(t *testing.T, cacheDir string) (raw string, recs []app.HookRecord) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cacheDir, "hooklog.ndjson"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r app.HookRecord
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		recs = append(recs, r)
	}
	return string(b), recs
}

func partsSum(p *app.HookParts) int {
	return p.Rules + p.Work + p.Handoffs + p.Guide + p.Channel + p.Other
}

// hookLogCase runs one hook as session sess and returns what it printed.
type hookLogCase struct {
	name  string
	setup func(t *testing.T) (cacheDir string, run func(sess string) string)
}

// hookLogCases grows one case per hook (T2 to T9 of F-0668).
var hookLogCases = []hookLogCase{
	{"session-context", func(t *testing.T) (string, func(string) string) {
		projDir, cacheDir, _ := boundWork(t, "s-ok")
		withProjection(t, projDir)
		return cacheDir, func(sess string) string {
			out, err := execCerneStdin(t, sessionPayload(sess, projDir, "startup"), "hook", "session-context")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"session-start (Claude Code)", func(t *testing.T) (string, func(string) string) {
		projDir, cacheDir, _ := boundWork(t, "s-ok")
		t.Setenv("CERNE_HOOK_RULES_BYTES", "321")
		return cacheDir, func(sess string) string {
			out, err := execCerneStdin(t, channelStartPayload(t, sess, projDir), "hook", "channel", "--point", "session-start")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"subagent (envelope)", func(t *testing.T) (string, func(string) string) {
		projDir, _, repoDir := setupProject(t)
		return filepath.Dir(repoDir), func(sess string) string {
			t.Setenv("CERNE_HOOK_PAYLOAD", sessionPayload(sess, projDir, ""))
			out, err := execCerneStdin(t, "rules\nwork", "hook", "envelope", "--event", "SubagentStart")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"subagent (Copilot)", func(t *testing.T) (string, func(string) string) {
		boardOff(t)
		t.Setenv("CLAUDE_ENV_FILE", "")
		projDir, _, repoDir := setupProject(t)
		w := startBoundWork(t, projDir, repoDir, "s-ok", "Mexer no servidor")
		// Both sessions on the same work: a bound session's block names it (F-0661).
		if err := app.BindSession(filepath.Dir(repoDir), "s-broken", w); err != nil {
			t.Fatal(err)
		}
		return filepath.Dir(repoDir), func(sess string) string {
			p := `{"sessionId":"` + sess + `","cwd":` + jsonString(projDir) + `,"agentId":"sub-1","agentName":"x","parentAgentId":"` + sess + `"}`
			out, err := execCerneStdin(t, p, "hook", "subagent-context", "--format", "copilot")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"tool-notes and after-notes", func(t *testing.T) (string, func(string) string) {
		projDir, repoDir := toolNotesProject(t, []string{"Gotcha do go build", "bash:go"})
		noSSH(t)
		return filepath.Dir(repoDir), func(sess string) string {
			out, err := execCerneStdin(t, bashJSON(t, sess, projDir, "go build ./..."), "hook", "tool-notes")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"merge refusal", func(t *testing.T) (string, func(string) string) {
		projDir, _, repoDir := setupProject(t)
		cfg, _, _ := project.LoadConfig(projDir)
		cfg.Gates.Accept = project.GateMerge
		if err := project.SaveConfig(projDir, cfg); err != nil {
			t.Fatal(err)
		}
		return filepath.Dir(repoDir), func(sess string) string {
			out, err := execCerneStdin(t, bashJSON(t, sess, projDir, "gh pr merge 12"), "hook", "tool-notes")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"prompt-notes", func(t *testing.T) (string, func(string) string) {
		projDir, _, repoDir := setupProject(t)
		seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Webhook do cliente retorna timeout após deploy", "body"}})
		return filepath.Dir(repoDir), func(sess string) string {
			out, err := execCerneStdin(t, promptJSON(t, sess, projDir, promptSymptom), "hook", "prompt-notes")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"gate refusal", func(t *testing.T) (string, func(string) string) {
		projDir, _, repoDir := setupProject(t)
		enableWorkGate(t, projDir)
		return filepath.Dir(repoDir), func(sess string) string {
			out, err := execCerneStdin(t, editJSON(t, sess, projDir, "internal/a.go"), "hook", "work-gate")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"stop", func(t *testing.T) (string, func(string) string) {
		projDir, cacheDir, _ := boundWork(t, "s-ok")
		app.BindSession(cacheDir, "s-broken", "W-0001")
		return cacheDir, func(sess string) string {
			out, err := execCerneStdin(t, stopPayload(t, sess, projDir), "hook", "stop-check")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
	{"bind", func(t *testing.T) (string, func(string) string) {
		projDir, _, repoDir := setupProject(t)
		seedOut, err := execCerne(t, "feature", "new", "Semente", "--context", "ctx", "--dir", projDir)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Dir(repoDir), func(sess string) string {
			return runBindWork(t, sess, projDir, `cerne feature new "Semente" --context ctx`, seedOut)
		}
	}},
	{"provenance", func(t *testing.T) (string, func(string) string) {
		projDir, _, repoDir := setupProject(t)
		writeAuthoredDoc(t, projDir, ".docs/current/features/F-0001-coisa/spec.md", "F-0001",
			"Baseado em https://exemplo.org/artigo-que-moldou.")
		return filepath.Dir(repoDir), func(sess string) string {
			stdin := hookJSON(t, sess, projDir, "Bash", map[string]any{"command": "cerne push"},
				map[string]any{"stdout": "Sent: 1 document(s) (snapshot abc)."})
			out, err := execCerneStdin(t, stdin, "hook", "provenance")
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
	}},
}

// F-0668 crit. 4: with the log unwritable, a hook answers byte for byte as
// with a good one.
func TestHookLogFailureKeepsAnswer(t *testing.T) {
	for _, c := range hookLogCases {
		t.Run(c.name, func(t *testing.T) {
			cacheDir, run := c.setup(t)
			good := run("s-ok")
			if _, recs := readHookLog(t, cacheDir); len(recs) == 0 {
				t.Fatal("the good run logged nothing")
			}
			path := filepath.Join(cacheDir, "hooklog.ndjson")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			broken := run("s-broken")
			// Both session ids read as one: the work list names every bound session.
			norm := func(s string) string { return strings.ReplaceAll(s, "s-broken", "s-ok") }
			if got := norm(broken); got != norm(good) {
				t.Fatalf("answer changed:\n%s\n---\n%s", got, good)
			}
		})
	}
}

// F-0668 crit. 1, 3: the session-context start block is logged with the size
// of the text the agent got, split by part, and none of the text.
func TestHookSessionContextRecordsHookLine(t *testing.T) {
	projDir, cacheDir, _ := boundWork(t, "sess-h")
	withProjection(t, projDir)
	out, err := execCerneStdin(t, sessionPayload("sess-h", projDir, "startup"), "hook", "session-context")
	if err != nil {
		t.Fatal(err)
	}
	var sc sessionContext
	if err := json.Unmarshal([]byte(out), &sc); err != nil {
		t.Fatal(err)
	}
	text := sc.HookSpecificOutput.AdditionalContext
	raw, recs := readHookLog(t, cacheDir)
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	r := recs[0]
	if r.Hook != "session-start" || r.Event != "SessionStart" || r.Session != "sess-h" || r.Bytes != len(text) {
		t.Fatalf("rec = %+v, text %d bytes", r, len(text))
	}
	if r.Parts == nil || r.Parts.Rules == 0 || r.Parts.Work == 0 || partsSum(r.Parts) != r.Bytes {
		t.Fatalf("parts = %+v, bytes %d", r.Parts, r.Bytes)
	}
}

func channelStartPayload(t *testing.T, sess, projDir string) string {
	t.Helper()
	t.Setenv("CLAUDE_ENV_FILE", "")
	return sessionStartJSON(t, sess, projDir)
}

// F-0668 crit. 1, 3: the Claude Code start block is logged with the rules
// size the script passed by environment, and the board split into work and
// handoffs; the parts add up to the bytes.
func TestHookChannelRecordsSessionStart(t *testing.T) {
	projDir, cacheDir, repoDir := boundWork(t, "sess-ch")
	saveHO(t, repoDir, "HO-0004", "W-0001", "rodar a suíte", time.Now().UTC().Add(-3*time.Hour))
	t.Setenv("CERNE_HOOK_RULES_BYTES", " 1234\n")
	out, err := execCerneStdin(t, channelStartPayload(t, "sess-ch", projDir), "hook", "channel", "--point", "session-start")
	if err != nil {
		t.Fatal(err)
	}
	raw, recs := readHookLog(t, cacheDir)
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	r := recs[0]
	if r.Hook != "session-start" || r.Event != "SessionStart" || r.Session != "sess-ch" || r.Bytes != 1234+len(out) {
		t.Fatalf("rec = %+v, out %d bytes", r, len(out))
	}
	if p := r.Parts; p == nil || p.Rules != 1234 || p.Work == 0 || p.Handoffs == 0 || partsSum(p) != r.Bytes {
		t.Fatalf("parts = %+v", r.Parts)
	}

	// Without the variable (an older script): no rules, the line is still there.
	t.Setenv("CERNE_HOOK_RULES_BYTES", "")
	if _, err := execCerneStdin(t, channelStartPayload(t, "sess-ch2", projDir), "hook", "channel", "--point", "session-start"); err != nil {
		t.Fatal(err)
	}
	_, recs = readHookLog(t, cacheDir)
	if len(recs) != 2 || recs[1].Parts.Rules != 0 || recs[1].Bytes == 0 {
		t.Fatalf("recs = %+v", recs)
	}
}

// F-0668 crit. 1: the subagent point logs nothing: the envelope does (T4).
func TestHookChannelSubagentRecordsNothing(t *testing.T) {
	projDir, cacheDir, _ := boundWork(t, "sess-sa")
	t.Setenv("CERNE_HOOK_RULES_BYTES", "99")
	if _, err := execCerneStdin(t, channelStartPayload(t, "sess-sa", projDir), "hook", "channel", "--point", "subagent"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := readHookLog(t, cacheDir); raw != "" {
		t.Fatalf("log = %s", raw)
	}
}

// F-0668 crit. 1: the envelope logs the subagent block against the session in
// CERNE_HOOK_PAYLOAD; without the variable it logs nothing.
func TestHookEnvelopeRecordsSubagent(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	text := "rules\n#7 W-0001: build verde"
	t.Setenv("CERNE_HOOK_PAYLOAD", sessionPayload("sess-sub", projDir, ""))
	out, err := execCerneStdin(t, text, "hook", "envelope", "--event", "SubagentStart")
	if err != nil {
		t.Fatal(err)
	}
	raw, recs := readHookLog(t, cacheDir)
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	if r := recs[0]; r.Hook != "subagent" || r.Event != "SubagentStart" || r.Session != "sess-sub" || r.Bytes != len(text) {
		t.Fatalf("rec = %+v", r)
	}

	t.Setenv("CERNE_HOOK_PAYLOAD", "")
	again, err := execCerneStdin(t, text, "hook", "envelope", "--event", "SubagentStart")
	if err != nil || again != out {
		t.Fatalf("answer changed: %q vs %q (%v)", again, out, err)
	}
	if _, recs = readHookLog(t, cacheDir); len(recs) != 1 {
		t.Fatalf("a run without the payload logged: %+v", recs)
	}
}

// F-0668 crit. 1: the Copilot's own subagent path logs the block it prints.
func TestHookSubagentContextCopilotRecords(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	payload := `{"sessionId":"sess-a","cwd":` + jsonString(projDir) + `,"agentId":"sub-1","agentName":"explore","parentAgentId":"sess-a"}`
	out, err := execCerneStdin(t, payload, "hook", "subagent-context", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		AdditionalContext string `json:"additionalContext"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	raw, recs := readHookLog(t, filepath.Dir(repoDir))
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	if r := recs[0]; r.Hook != "subagent" || r.Event != "SubagentStart" || r.Session != "sess-a" || r.Bytes != len(env.AdditionalContext) {
		t.Fatalf("rec = %+v, context %d bytes", r, len(env.AdditionalContext))
	}
}

// F-0668 crit. 1: the tool notes are logged before (tool-notes) and after
// (after-notes) the tool, with the ids of the notes delivered and no title.
func TestHookToolNotesRecordsHookLine(t *testing.T) {
	projDir, repoDir := toolNotesProject(t,
		[]string{"Gotcha do go build", "bash:go"},
		[]string{"Cuidado com o git", "bash:git"},
	)
	noSSH(t)
	out, err := execCerneStdin(t, bashJSON(t, "sess-tn", projDir, "go build ./..."), "hook", "tool-notes")
	if err != nil {
		t.Fatal(err)
	}
	before := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext
	outA, err := execCerneStdin(t, bashJSON(t, "sess-tn", projDir, "git status"), "hook", "tool-notes", "--after", "--format", "gemini")
	if err != nil {
		t.Fatal(err)
	}
	after := channelEnvelope(t, outA).HookSpecificOutput.AdditionalContext
	raw, recs := readHookLog(t, filepath.Dir(repoDir))
	if len(recs) != 2 {
		t.Fatalf("lines = %s", raw)
	}
	if r := recs[0]; r.Hook != "tool-notes" || r.Event != "PreToolUse" || r.Session != "sess-tn" || r.Bytes != len(before) || strings.Join(r.Notes, ",") != "N-0001" {
		t.Fatalf("before = %+v", r)
	}
	if r := recs[1]; r.Hook != "after-notes" || r.Event != "AfterTool" || r.Bytes != len(after) || strings.Join(r.Notes, ",") != "N-0002" {
		t.Fatalf("after = %+v", r)
	}
}

// F-0668 crit. 1: a merge the gate refuses is a gate line, sized by its reason.
func TestToolNotesMergeDenyRecordsGate(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Gates.Accept = project.GateMerge
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerneStdin(t, bashJSON(t, "sess-m", projDir, "gh pr merge 12"), "hook", "tool-notes"); err != nil {
		t.Fatal(err)
	}
	_, recs := readHookLog(t, filepath.Dir(repoDir))
	if len(recs) != 1 || recs[0].Hook != "gate" || recs[0].Event != "PreToolUse" || recs[0].Bytes != len(mergeDenyReason) {
		t.Fatalf("recs = %+v", recs)
	}
}

// F-0668 crit. 1: the prompt notes are logged with the ids injected, sized
// like the additionalContext; the title stays out of the log.
func TestPromptNotesRecordsHookLine(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{
		"N-0001": {"Webhook do cliente retorna timeout após deploy", "body"},
	})
	out, err := execCerneStdin(t, promptJSON(t, "sess-p", projDir, promptSymptom), "hook", "prompt-notes")
	if err != nil {
		t.Fatal(err)
	}
	ctx := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext
	raw, recs := readHookLog(t, filepath.Join(filepath.Dir(repoDir)))
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	if r := recs[0]; r.Hook != "prompt-notes" || r.Event != "UserPromptSubmit" || r.Session != "sess-p" || r.Bytes != len(ctx) || strings.Join(r.Notes, ",") != "N-0001" {
		t.Fatalf("rec = %+v", r)
	}
	// Nothing delivered, nothing logged.
	if _, err := execCerneStdin(t, promptJSON(t, "sess-p", projDir, promptSymptom), "hook", "prompt-notes"); err != nil {
		t.Fatal(err)
	}
	if _, recs = readHookLog(t, filepath.Dir(repoDir)); len(recs) != 1 {
		t.Fatalf("a silent run logged: %+v", recs)
	}
}

// F-0668 crit. 1: the gate logs a refusal (sized by its reason) and, with the
// gate off, the notes it injects on an edit (with their ids).
func TestHookWorkGateRecordsDenyAndNotes(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	enableWorkGate(t, projDir)
	out, err := execCerneStdin(t, editJSON(t, "sess-g", projDir, "internal/a.go"), "hook", "work-gate")
	if err != nil {
		t.Fatal(err)
	}
	var d gateDeny
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	_, recs := readHookLog(t, cacheDir)
	if len(recs) != 1 || recs[0].Hook != "gate" || recs[0].Event != "PreToolUse" || recs[0].Session != "sess-g" ||
		recs[0].Bytes != len(d.HookSpecificOutput.PermissionDecisionReason) || len(recs[0].Notes) != 0 {
		t.Fatalf("deny: %+v", recs)
	}

	cfg, _, _ := project.LoadConfig(projDir)
	cfg.Gates.WorkGate = "off"
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Release script", "run infra/release.sh"}})
	out, err = execCerneStdin(t, editJSON(t, "sess-g", projDir, "infra/release.sh"), "hook", "work-gate")
	if err != nil {
		t.Fatal(err)
	}
	ctx := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext
	raw, recs := readHookLog(t, cacheDir)
	if len(recs) != 2 || recs[1].Hook != "gate" || recs[1].Bytes != len(ctx) || strings.Join(recs[1].Notes, ",") != "N-0001" {
		t.Fatalf("notes: %s", raw)
	}
}

// F-0668 crit. 1: the end-of-turn reminders are logged, sized like the text.
func TestHookStopRecordsHookLine(t *testing.T) {
	projDir, cacheDir, _ := boundWork(t, "sess-stop")
	out, err := execCerneStdin(t, stopPayload(t, "sess-stop", projDir), "hook", "stop-check")
	if err != nil {
		t.Fatal(err)
	}
	var sc stopContext
	if err := json.Unmarshal([]byte(out), &sc); err != nil {
		t.Fatal(err)
	}
	raw, recs := readHookLog(t, cacheDir)
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	if r := recs[0]; r.Hook != "stop" || r.Event != "Stop" || r.Session != "sess-stop" || r.Bytes != len(sc.HookSpecificOutput.AdditionalContext) {
		t.Fatalf("rec = %+v", r)
	}
}

// F-0668 crit. 1: the notice a card born incomplete earns is logged as bind.
func TestHookBindRecordsHookLine(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedOut, err := execCerne(t, "feature", "new", "Semente", "--context", "ctx", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	out := runBindWork(t, "sess-bind", projDir, `cerne feature new "Semente" --context ctx`, seedOut)
	var env postToolContext
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	raw, recs := readHookLog(t, filepath.Dir(repoDir))
	if len(recs) != 1 {
		t.Fatalf("lines = %s", raw)
	}
	if r := recs[0]; r.Hook != "bind" || r.Event != "PostToolUse" || r.Session != "sess-bind" || r.Bytes != len(env.HookSpecificOutput.AdditionalContext) {
		t.Fatalf("rec = %+v", r)
	}
}

// F-0668 crit. 1: the source reminder is logged as provenance; a clean push,
// which says nothing, logs nothing.
func TestHookProvenanceRecordsHookLine(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	writeAuthoredDoc(t, projDir, ".docs/current/features/F-0001-coisa/spec.md", "F-0001",
		"Baseado em https://exemplo.org/artigo-que-moldou.")
	stdin := hookJSON(t, "s-prov", projDir, "Bash",
		map[string]any{"command": "cerne push"},
		map[string]any{"stdout": "Sent: 1 document(s) (snapshot abc)."})
	out, err := execCerneStdin(t, stdin, "hook", "provenance")
	if err != nil {
		t.Fatal(err)
	}
	var env postToolContext
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	_, recs := readHookLog(t, filepath.Dir(repoDir))
	if len(recs) != 1 || recs[0].Hook != "provenance" || recs[0].Event != "PostToolUse" || recs[0].Bytes != len(env.HookSpecificOutput.AdditionalContext) {
		t.Fatalf("recs = %+v", recs)
	}
	writeAuthoredDoc(t, projDir, ".docs/current/features/F-0001-coisa/spec.md", "F-0001", "Só prosa sem URL.")
	if _, err := execCerneStdin(t, stdin, "hook", "provenance"); err != nil {
		t.Fatal(err)
	}
	if _, recs = readHookLog(t, filepath.Dir(repoDir)); len(recs) != 1 {
		t.Fatalf("a clean push logged: %+v", recs)
	}
}

// F-0668 crit. 1: where the hook's text does not reach the agent (a Copilot
// process running the .claude hooks), nothing is logged.
func TestRecordHookSkipsWhenTheTextIsNotDelivered(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	rec := app.HookRecord{Hook: app.HookStop, Event: "Stop", Bytes: 10}
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
	recordHook(projDir, hookInput{SessionID: "s1"}, "claude", rec)
	if raw, _ := readHookLog(t, cacheDir); raw != "" {
		t.Fatalf("logged a text the agent never got: %s", raw)
	}
	recordHook(projDir, hookInput{SessionID: "s1"}, "copilot", rec) // control: it does deliver
	if _, recs := readHookLog(t, cacheDir); len(recs) != 1 {
		t.Fatalf("the control logged %+v", recs)
	}
}

// F-0668 crit. 1: a clone that is not the project's own (F-0434) gets no line.
func TestRecordHookSkipsForeignClone(t *testing.T) {
	projA, _, projB := foreignPair(t)
	cacheDir, err := project.CacheDir("demo")
	if err != nil {
		t.Fatal(err)
	}
	rec := app.HookRecord{Hook: app.HookStop, Event: "Stop", Bytes: 10}
	recordHook(projB, hookInput{SessionID: "s1"}, "claude", rec)
	if raw, _ := readHookLog(t, cacheDir); raw != "" {
		t.Fatalf("logged for a foreign clone: %s", raw)
	}
	recordHook(projA, hookInput{SessionID: "s1"}, "claude", rec) // control: the owner logs
	if _, recs := readHookLog(t, cacheDir); len(recs) != 1 {
		t.Fatalf("the control logged %+v", recs)
	}
}
