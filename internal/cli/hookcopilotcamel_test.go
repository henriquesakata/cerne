package cli

import (
	"github.com/henriquesakata/cerne/internal/hooks"
	"time"

	"bytes"
	"encoding/json"
	"fmt"
	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// copilotFixtureDir is the newest Copilot CLI fixture directory.
const copilotFixtureDir = "testdata/copilot/cli-1.0.128"

func copilotFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(copilotFixtureDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decodeBytes(t *testing.T, b []byte) hookInput {
	t.Helper()
	in, err := decodeHookInput(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return in
}

// canon compacts a JSON value so two spellings of the same value compare equal.
func canon(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("not JSON: %s", raw)
	}
	return v
}

// F-0625 crit. 1
// F-0729 crit. 1, 3: the failure says the fix; the preflight runs this test.
func TestDecodeHookInput_CopilotCamelCase(t *testing.T) {
	pairs := []struct{ camel, snake string }{
		{"camel-sessionStart", "pascal-SessionStart"},
		{"camel-userPromptSubmitted", "pascal-UserPromptSubmit"},
		{"camel-preToolUse", "pascal-PreToolUse"},
		{"camel-postToolUse", "pascal-PostToolUse"},
		{"camel-agentStop", "pascal-Stop"},
		{"camel-preCompact", "pascal-PreCompact"},
		{"camel-subagentStart", "pascal-SubagentStart"},
	}
	for _, p := range pairs {
		t.Run(p.camel, func(t *testing.T) {
			c := decodeBytes(t, copilotFixture(t, p.camel+".github-hooks.json"))
			s := decodeBytes(t, copilotFixture(t, p.snake+".github-hooks.json"))
			if c.SessionID == "" {
				t.Fatalf("camelCase payload decoded without a SessionID: %+v", c)
			}
			// The alias spells the tool name the Claude way; the camelCase
			// payload keeps Copilot's own.
			if c.ToolName != "" && !strings.EqualFold(c.ToolName, s.ToolName) {
				t.Errorf("ToolName = %q, snake %q", c.ToolName, s.ToolName)
			}
			c.ToolName, s.ToolName = "", ""
			for _, in := range []*hookInput{&c, &s} {
				in.ToolInput = mustJSON(t, canon(t, in.ToolInput))
				in.ToolResult = mustJSON(t, canon(t, in.ToolResult))
				in.ToolResponse = mustJSON(t, canon(t, in.ToolResponse))
			}
			if !reflect.DeepEqual(c, s) {
				var diff strings.Builder
				cv, sv := reflect.ValueOf(c), reflect.ValueOf(s)
				for i := range cv.NumField() {
					if a, b := cv.Field(i).Interface(), sv.Field(i).Interface(); !reflect.DeepEqual(a, b) {
						fmt.Fprintf(&diff, "\n  %s: camel %s, snake %s", cv.Type().Field(i).Name, mustJSON(t, a), mustJSON(t, b))
					}
				}
				t.Errorf("camelCase and snake_case decode differently in:%s\n"+
					"A field of hookInput that Copilot also sends needs its camelCase name in copilotCamel "+
					"and a fill in mergeCopilot, both in internal/cli/hookgatecmd.go.", diff.String())
			}
		})
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// F-0625 crit. 1
func TestDecodeHookInput_CopilotToolArgsAndResult(t *testing.T) {
	cases := []struct {
		name, payload string
		wantInput     string // canonical JSON of ToolInput
		wantFailed    bool
	}{
		{"object", `{"sessionId":"s","toolName":"bash","toolArgs":{"command":"ls"}}`, `{"command":"ls"}`, false},
		{"string of an object", `{"sessionId":"s","toolName":"bash","toolArgs":"{\"command\":\"ls\"}"}`, `{"command":"ls"}`, false},
		{"patch string", `{"sessionId":"s","toolName":"apply_patch","toolArgs":"*** Begin Patch\n*** End Patch"}`, `"*** Begin Patch\n*** End Patch"`, false},
		{"snake wins", `{"session_id":"a","sessionId":"b","tool_name":"Bash","toolName":"bash","tool_input":{"command":"x"},"toolArgs":{"command":"y"}}`, `{"command":"x"}`, false},
		{"resultType failure", `{"sessionId":"s","toolName":"bash","toolResult":{"resultType":"failure","textResultForLlm":"boom"}}`, ``, true},
		{"shell exit code", `{"sessionId":"s","toolName":"bash","toolResult":{"resultType":"success","textResultForLlm":"out\n<shellId: 1 completed with exit code 2>"}}`, ``, true},
		{"success", `{"sessionId":"s","toolName":"bash","toolResult":{"resultType":"success","textResultForLlm":"ok\n<shellId: 1 completed with exit code 0>"}}`, ``, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := decodeBytes(t, []byte(c.payload))
			if c.wantInput != "" {
				var want any
				_ = json.Unmarshal([]byte(c.wantInput), &want)
				if got := canon(t, in.ToolInput); !reflect.DeepEqual(got, want) {
					t.Errorf("ToolInput = %s, want %s", in.ToolInput, c.wantInput)
				}
			}
			if got := toolFailed(in); got != c.wantFailed {
				t.Errorf("toolFailed = %v, want %v", got, c.wantFailed)
			}
			if c.name == "snake wins" && (in.SessionID != "a" || in.ToolName != "Bash") {
				t.Errorf("snake_case did not win: %+v", in)
			}
		})
	}
}

// F-0625 crit. 2
func TestDecodeHookInput_CopilotSubagentIdentity(t *testing.T) {
	const main = "__SESSION__"
	t.Run("agentStop inside a subagent", func(t *testing.T) {
		in := decodeBytes(t, copilotFixture(t, "camel-agentStop-subagent.github-hooks.json"))
		if in.SessionID != main || in.AgentID != "__AGENT__" || in.ParentAgentID != main {
			t.Errorf("session %q agent %q parent %q", in.SessionID, in.AgentID, in.ParentAgentID)
		}
	})
	t.Run("subagentStart names the subagent in agentId", func(t *testing.T) {
		in := decodeBytes(t, copilotFixture(t, "camel-subagentStart.github-hooks.json"))
		if in.SessionID != main || in.AgentID != "__AGENT__" {
			t.Errorf("session %q agent %q", in.SessionID, in.AgentID)
		}
	})
	t.Run("sessionId is the agent when agentId is absent", func(t *testing.T) {
		in := decodeBytes(t, []byte(`{"sessionId":"sub","parentAgentId":"main"}`))
		if in.SessionID != "main" || in.AgentID != "sub" {
			t.Errorf("session %q agent %q", in.SessionID, in.AgentID)
		}
	})
	t.Run("main session has no agent", func(t *testing.T) {
		in := decodeBytes(t, copilotFixture(t, "camel-agentStop.github-hooks.json"))
		if in.SessionID != main || in.AgentID != "" || in.ParentAgentID != "" {
			t.Errorf("%+v", in)
		}
	})
}

// copilotStopIn is the stdin of an agentStop hook, as Copilot spells it.
func copilotStopIn(t *testing.T, sess, cwd string, extra map[string]any) string {
	t.Helper()
	m := map[string]any{"sessionId": sess, "cwd": cwd, "stopReason": "end_turn", "stop_hook_active": false}
	for k, v := range extra {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// boundWork opens a work in the project and binds the session to it.
func bindNewWork(t *testing.T, projDir, cacheDir, sess string) {
	t.Helper()
	if out, err := execCerne(t, "work", "start", "Investigar erro X", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(cacheDir, sess, "W-0001"); err != nil {
		t.Fatal(err)
	}
}

// F-0625 crit. 3, 4
func TestHookStopCheckCopilotBlocksOnceWhenDue(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)

	if out, err := execCerneStdin(t, copilotStopIn(t, "sess-none", projDir, nil), "hook", "stop-check", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("nothing due: out %q, err %v; want empty and exit 0", out, err)
	}

	bindNewWork(t, projDir, cacheDir, "sess-cp")
	stdin := copilotStopIn(t, "sess-cp", projDir, nil)
	out, err := execCerneStdin(t, stdin, "hook", "stop-check", "--format", "copilot")
	if err != nil {
		t.Fatalf("stop-check: %v\n%s", err, out)
	}
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("want exactly one JSON line, got %q", out)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(out), &env); err != nil || len(env) != 2 || env["decision"] != "block" {
		t.Fatalf("not a decision envelope: %q (%v)", out, err)
	}
	for _, want := range []string{"W-0001", "work done"} {
		if !strings.Contains(env["reason"], want) {
			t.Errorf("reason lacks %q: %s", want, env["reason"])
		}
	}
	// Marked once delivered: the next stop of the turn stays silent.
	if out, err := execCerneStdin(t, stdin, "hook", "stop-check", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("second stop: out %q, err %v; want silence", out, err)
	}
}

// F-0625 crit. 5
func TestHookStopCheckCopilotStopHookActiveKeepsTheRationing(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	bindNewWork(t, projDir, filepath.Dir(repoDir), "sess-loop")
	active := copilotStopIn(t, "sess-loop", projDir, map[string]any{"stop_hook_active": true})
	if out, err := execCerneStdin(t, active, "hook", "stop-check", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("stop_hook_active: out %q, err %v; want silence", out, err)
	}
	out, err := execCerneStdin(t, copilotStopIn(t, "sess-loop", projDir, nil), "hook", "stop-check", "--format", "copilot")
	if err != nil || !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "W-0001") {
		t.Fatalf("the next stop without the flag must deliver: %q, %v", out, err)
	}
}

// F-0625 crit. 2
func TestHookStopCheckCopilotSubagentIsSilentAndMarksNothing(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	bindNewWork(t, projDir, filepath.Dir(repoDir), "sess-main")
	sub := copilotStopIn(t, "sess-sub", projDir, map[string]any{"agentId": "sess-sub", "agentType": "explore", "parentAgentId": "sess-main"})
	if out, err := execCerneStdin(t, sub, "hook", "stop-check", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("subagent stop: out %q, err %v; want silence", out, err)
	}
	// Nothing was marked: the main session's stop still delivers the closeout.
	out, err := execCerneStdin(t, copilotStopIn(t, "sess-main", projDir, nil), "hook", "stop-check", "--format", "copilot")
	if err != nil || !strings.Contains(out, `"decision":"block"`) {
		t.Fatalf("main stop after the subagent's: %q, %v", out, err)
	}
}

// F-0625 crit. 6
func TestHookStopCheckCopilotDoesNotReadTheTranscriptAsClaudes(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0042", Title: "coisa", State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	if err := app.BindSession(cacheDir, "sess-cost", "F-0042"); err != nil {
		t.Fatal(err)
	}
	// A path of the shape Copilot reports, whose content is a Claude transcript
	// with cost lines, web calls and tool calls.
	ts := now.Add(time.Minute).Format(time.RFC3339Nano)
	writeTranscript(t, root, "sess-cost.jsonl", costLine(ts, "m1", "claude-opus-5-5", "", 1, 2, 3, 4))
	events := filepath.Join(root, "projects", "-tmp-p", "sess-cost.jsonl")
	out, err := execCerneStdin(t, copilotStopIn(t, "sess-cost", projDir, map[string]any{"transcriptPath": events}), "hook", "stop-check", "--format", "copilot")
	if err != nil || !strings.Contains(out, "F-0042") {
		t.Fatalf("closeout lost: %q, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "cost", "F-0042.json")); err == nil {
		t.Error("a Copilot transcriptPath was harvested as a Claude transcript")
	}

	// An unbound session whose transcript has tool calls and web calls gets
	// neither the work reminder (F-0614) nor the research one (F-0548).
	tr := stopTranscript(t, []string{webCall("a", "WebSearch"), webCall("b", "WebFetch"), webCall("c", "WebSearch")}, nil)
	out, err = execCerneStdin(t, copilotStopIn(t, "sess-unbound", projDir, map[string]any{"transcriptPath": tr}), "hook", "stop-check", "--format", "copilot")
	if err != nil || out != "" {
		t.Fatalf("unbound session: out %q, err %v; want silence", out, err)
	}
}

// copilotToolIn is the stdin of a camelCase tool hook.
func copilotToolIn(t *testing.T, sess, cwd, tool string, args any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"sessionId": sess, "cwd": cwd, "toolName": tool, "toolArgs": args})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// F-0625 crit. 7: Copilot may ignore the matcher of a camelCase entry, so the
// work gate itself leaves a view (which has a path) alone and gates the edit
// tools, by the raw toolName.
func TestHookWorkGateCopilotChecksTheToolName(t *testing.T) {
	projDir, _, _ := setupProject(t)
	enableWorkGate(t, projDir)
	patch := "*** Begin Patch\n*** Add File: internal/a.go\n+hi\n*** End Patch\n"
	for _, c := range []struct {
		tool string
		args any
		deny bool
	}{
		{"view", map[string]any{"path": "internal/a.go"}, false},
		{"bash", map[string]any{"command": "cat internal/a.go"}, false},
		{"create", map[string]any{"path": "internal/a.go", "file_text": "x"}, true},
		{"edit", map[string]any{"path": "internal/a.go", "old_str": "a", "new_str": "b"}, true},
		{"apply_patch", patch, true},
	} {
		out, err := execCerneStdin(t, copilotToolIn(t, "sess-name", projDir, c.tool, c.args), "hook", "work-gate", "--format", "copilot")
		if err != nil {
			t.Fatal(err)
		}
		if got := denied(t, out); got != c.deny {
			t.Errorf("%s: deny=%v, want %v\n%s", c.tool, got, c.deny, out)
		}
	}
}

// F-0625 crit. 7: the edit side of tool-notes names notes only for an edit
// tool; a view of the same file says nothing.
func TestHookToolNotesCopilotChecksTheToolName(t *testing.T) {
	projDir, _ := afterProject(t)
	args := map[string]any{"path": filepath.Join(projDir, "ui", "dist", "index.html")}
	out, err := execCerneStdin(t, copilotToolIn(t, "sess-view", projDir, "view", args), "hook", "tool-notes", "--after", "--format", "copilot")
	if err != nil || out != "" {
		t.Fatalf("view: out %q, err %v; want silence", out, err)
	}
	out, err = execCerneStdin(t, copilotToolIn(t, "sess-edit", projDir, "edit", args), "hook", "tool-notes", "--after", "--format", "copilot")
	if err != nil || !strings.Contains(out, "N-0002") {
		t.Fatalf("edit: out %q, err %v; want the edit note", out, err)
	}
}

// F-0625 crit. 8
func TestHookSubagentContextCopilot(t *testing.T) {
	boardOff(t)
	t.Setenv("CLAUDE_ENV_FILE", "")
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	startBoundWork(t, projDir, repoDir, "sess-b", "Revisar a interface")
	seedCardNotice(t, repoDir, "sess-a", cardLine)
	payload := `{"sessionId":"sess-a","cwd":` + jsonString(projDir) + `,"agentId":"sub-1","agentName":"explore","parentAgentId":"sess-a"}`

	for i := range 2 { // the notice is the parent's
		out, err := execCerneStdin(t, payload, "hook", "subagent-context", "--format", "copilot")
		if err != nil {
			t.Fatal(err)
		}
		var env map[string]string
		if err := json.Unmarshal([]byte(out), &env); err != nil || len(env) != 1 {
			t.Fatalf("run %d: want one additionalContext key, got %q (%v)", i+1, out, err)
		}
		if strings.Contains(env["additionalContext"], cardLine) {
			t.Errorf("run %d: the subagent took the notice:\n%s", i+1, env["additionalContext"])
		}
		for _, want := range []string{hooks.SubagentRules(), "Mexer no servidor", "Revisar a interface"} {
			if !strings.Contains(env["additionalContext"], want) {
				t.Errorf("run %d: context lacks %q:\n%s", i+1, want, env["additionalContext"])
			}
		}
	}
	// The parent session still gets its notice.
	if out, err := execCerneStdin(t, payload, "hook", "channel", "--point", "session-start"); err != nil || !strings.Contains(out, cardLine) {
		t.Fatalf("the subagent consumed the notice: %q, %v", out, err)
	}
	// No project: silence, exit 0 (N-0021).
	if out, err := execCerneStdin(t, `{"sessionId":"s","cwd":`+jsonString(t.TempDir())+`}`, "hook", "subagent-context", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("no project: %q, %v", out, err)
	}
}

// F-0625 crit. 9: preCompact records the compaction and prints nothing (the
// hook is notification-only); the first postToolUse after it carries the
// resume once.
func TestHookPrecompactCopilotResumesOnTheFirstPostToolUse(t *testing.T) {
	const sess = "copilot-cv"
	projDir, cacheDir, repoDir := boundWork(t, sess)
	saveHO(t, repoDir, "HO-0002", "W-0001", "run the suite", time.Now().UTC())

	pre := strings.Replace(string(copilotFixture(t, "camel-preCompact.github-hooks.json")), `"__PROJ__"`, jsonString(projDir), 1)
	pre = strings.Replace(pre, `"__SESSION__"`, jsonString(sess), 1)
	if out, err := execCerneStdin(t, pre, "hook", "precompact", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("precompact: out %q, err %v; want silence", out, err)
	}
	if b, err := os.ReadFile(filepath.Join(cacheDir, compactionsSubdir, sess)); err != nil || !strings.Contains(string(b), "W-0001") {
		t.Fatalf("compaction not recorded: %q, %v", b, err)
	}

	post := copilotToolIn(t, sess, projDir, "bash", map[string]any{"command": "ls"})
	out, err := execCerneStdin(t, post, "hook", "tool-notes", "--after", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not JSON: %q", out)
	}
	for _, want := range []string{"AFTER COMPACTION", "W-0001", "HO-0002", "run the suite"} {
		if !strings.Contains(env["additionalContext"], want) {
			t.Errorf("resume lacks %q:\n%s", want, env["additionalContext"])
		}
	}
	if out, err := execCerneStdin(t, post, "hook", "tool-notes", "--after", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("second postToolUse: out %q, err %v; want silence", out, err)
	}
}

// F-0625 crit. 10: userPromptSubmitted answers with a top-level
// additionalContext (probed to reach the model on CLI 1.0.128 and app 1.8.0,
// 2026-12-16): the card notices first, then the notes the prompt matches, both
// consumed, even when the process env says it is the Copilot CLI.
func TestHookPromptNotesCopilotFormat(t *testing.T) {
	t.Setenv("COPILOT_CLI", "1")
	projDir, _, repoDir := setupProject(t)
	seedEditNotes(t, repoDir, map[string][2]string{
		"N-0001": {"Webhook do cliente retorna timeout após deploy", "SECRET BODY raise the proxy timeout"},
	})
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	startBoundWork(t, projDir, repoDir, "sess-b", "Revisar a interface")
	seedCardNotice(t, repoDir, "sess-a", cardLine)
	in := `{"sessionId":"sess-a","cwd":` + jsonString(projDir) + `,"prompt":` + jsonString(promptSymptom) + `}`

	out, err := execCerneStdin(t, in, "hook", "prompt-notes", "--format", "copilot")
	if err != nil {
		t.Fatal(err)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(out), &env); err != nil || len(env) != 1 {
		t.Fatalf("want one top-level additionalContext, got %q (%v)", out, err)
	}
	ctx := env["additionalContext"]
	if !strings.HasPrefix(ctx, "cerne: card state changed") || !strings.Contains(ctx, cardLine) ||
		!strings.Contains(ctx, "N-0001 — Webhook do cliente retorna timeout após deploy") || strings.Contains(ctx, "SECRET BODY") {
		t.Fatalf("context = %q", ctx)
	}
	if out, err := execCerneStdin(t, in, "hook", "prompt-notes", "--format", "copilot"); err != nil || out != "" {
		t.Fatalf("second prompt: out %q, err %v; the notice and the note were consumed", out, err)
	}
}

// copilotEventPairs maps each camelCase event to the PascalCase alias Copilot
// also accepts for it.
var copilotEventPairs = map[string]string{
	"sessionStart": "SessionStart", "sessionEnd": "SessionEnd", "userPromptSubmitted": "UserPromptSubmit",
	"preToolUse": "PreToolUse", "postToolUse": "PostToolUse", "postToolUseFailure": "PostToolUseFailure",
	"preMcpToolCall": "PreMcpToolCall", "agentStop": "Stop", "subagentStart": "SubagentStart",
	"subagentStop": "SubagentStop", "preCompact": "PreCompact", "notification": "Notification",
	"permissionRequest": "PermissionRequest",
}

// F-0625 crit. 13: every fixture of every captured version decodes with a
// SessionID; the tool events carry toolName and toolArgs (tool_name and
// tool_input in the alias), the postToolUse its result; and the layers that
// fired for one event agree on the session.
func TestCopilotPayloadContract(t *testing.T) {
	dirs, _ := filepath.Glob("testdata/copilot/*")
	if len(dirs) == 0 {
		t.Fatal("no fixture directory under testdata/copilot")
	}
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*-*.*.json"))
		sessions := map[string]map[string]string{} // token → source → SessionID
		for _, f := range files {
			base := filepath.Base(f)
			token, source, ok := strings.Cut(strings.TrimSuffix(base, ".json"), ".")
			if !ok || !(strings.HasPrefix(token, "camel-") || strings.HasPrefix(token, "pascal-")) {
				continue
			}
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			in, err := decodeHookInput(bytes.NewReader(raw))
			if err != nil {
				t.Errorf("%s: %v", f, err)
				continue
			}
			if in.SessionID == "" {
				t.Errorf("%s: decoded without a SessionID", f)
			}
			event := token[strings.Index(token, "-")+1:]
			switch strings.ToLower(event) {
			case "pretooluse", "posttooluse", "posttoolusefailure":
				if in.ToolName == "" || len(in.ToolInput) == 0 {
					t.Errorf("%s: tool event without toolName/toolArgs: %+v", f, in)
				}
			}
			if strings.EqualFold(event, "postToolUse") && len(in.ToolResult) == 0 {
				t.Errorf("%s: postToolUse without toolResult", f)
			}
			if sessions[token] == nil {
				sessions[token] = map[string]string{}
			}
			sessions[token][source] = in.SessionID
		}
		for token, bySource := range sessions {
			var first, firstSource string
			for source, sid := range bySource {
				if first == "" {
					first, firstSource = sid, source
				} else if sid != first {
					t.Errorf("%s %s: layers disagree on the session (%s=%q, %s=%q)", dir, token, firstSource, first, source, sid)
				}
			}
		}
		// The alias of an event names the same session as its camelCase form.
		for camel, pascal := range copilotEventPairs {
			for source, sid := range sessions["camel-"+camel] {
				if other, ok := sessions["pascal-"+pascal][source]; ok && other != sid {
					t.Errorf("%s %s/%s: camelCase %q, alias %q", dir, camel, source, sid, other)
				}
			}
		}
	}
}
