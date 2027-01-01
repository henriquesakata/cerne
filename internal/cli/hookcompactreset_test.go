package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// builtCerne is the folder of a cerne compiled from this tree, for the tests
// that run the commands `cerne hook install` wires.
func builtCerne(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "cerne"), "../../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// installedCommand is the command the installed config of tool wires to event
// whose text has part.
func installedCommand(t *testing.T, projDir, tool, event, part string) string {
	t.Helper()
	file := map[string]string{
		"claude": ".claude/settings.json", "codex": ".codex/hooks.json",
		"cursor": ".cursor/hooks.json", "copilot": ".github/hooks/cerne.json",
	}[tool]
	raw, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(file)))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ Hooks map[string]any }
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	var found string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			for k, e := range v {
				if s, ok := e.(string); ok && (k == "command" || k == "bash") && strings.Contains(s, part) {
					found = s
				}
				walk(e)
			}
		}
	}
	walk(cfg.Hooks[event])
	if found == "" {
		t.Fatalf("%s wires no %q to %s:\n%s", tool, part, event, raw)
	}
	return found
}

// runInstalled runs installedCommand in projDir, with the cerne of bin first.
func runInstalled(t *testing.T, bin, projDir, tool, event, part string, payload map[string]any) string {
	t.Helper()
	command := installedCommand(t, projDir, tool, event, part)
	cmd := exec.Command("bash", "-c", command)
	cmd.Dir = projDir
	cmd.Stdin = strings.NewReader(payloadString(t, payload))
	copilot := ""
	if tool == "copilot" {
		copilot = "1"
	}
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"CLAUDE_PROJECT_DIR="+projDir, "HOME="+t.TempDir(), "CLAUDE_ENV_FILE=", "COPILOT_CLI="+copilot,
		"CERNE_SESSION=", "CLAUDE_CODE_SESSION_ATTENDED=", "CERNE_NO_AGENT_HOOKS=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}
	return string(out)
}

// installFor wires the hooks of tool. The Copilot also runs the .claude layer
// (N-0232), so it gets both.
func installFor(t *testing.T, projDir, tool string) {
	t.Helper()
	providers := []string{tool}
	if tool == "copilot" {
		providers = []string{"claude", "copilot"}
	}
	for _, p := range providers {
		mustCerne(t, "hook", "install", "--provider", p, "--dir", projDir)
	}
}

// compactionEnv is one tool's session in a fixture project.
type compactionEnv struct {
	bin, projDir, tool, sess string
	calls                    int
}

// payload is the tool's payload of an event, by agent when one is named, with
// the fields given.
func (e *compactionEnv) payload(event, agent string, fields map[string]any) map[string]any {
	e.calls++
	m := map[string]any{"cwd": e.projDir}
	switch e.tool {
	case "copilot":
		m["sessionId"] = e.sess
		if agent != "" {
			m["sessionId"], m["parentAgentId"] = agent, e.sess
		}
	case "cursor":
		m["session_id"], m["hook_event_name"] = e.sess, event
		m["cursor_version"], m["generation_id"] = "3.25.6", fmt.Sprintf("g%d", e.calls)
		m["workspace_roots"] = []string{e.projDir}
	default:
		m["session_id"], m["hook_event_name"] = e.sess, event
		if agent != "" {
			m["agent_id"], m["agent_type"] = agent, "dev"
		}
	}
	for k, v := range fields {
		m[k] = v
	}
	return m
}

// shell is what the tool's command reminder says about command.
func (e *compactionEnv) shell(t *testing.T, agent, command string) string {
	t.Helper()
	input := map[string]any{"command": command}
	switch e.tool {
	case "copilot":
		out := runInstalled(t, e.bin, e.projDir, e.tool, "postToolUse", "tool-notes",
			e.payload("", agent, map[string]any{"toolName": "bash", "toolArgs": input}))
		if agent == "" { // the .claude layer of the same call says nothing
			claude := map[string]any{"session_id": e.sess, "cwd": e.projDir, "tool_name": "Bash", "tool_input": input}
			if second := runInstalled(t, e.bin, e.projDir, "claude", "PreToolUse", "cerne-tool-notes", claude); second != "" {
				t.Fatalf("the .claude layer delivered too:\n%s", second)
			}
		}
		return out
	case "cursor":
		return runInstalled(t, e.bin, e.projDir, e.tool, "postToolUse", "tool-notes",
			e.payload("postToolUse", "", map[string]any{"tool_name": "Shell", "tool_input": input}))
	}
	part := map[string]string{"claude": "cerne-tool-notes", "codex": "hook tool-notes"}[e.tool]
	return runInstalled(t, e.bin, e.projDir, e.tool, "PreToolUse", part,
		e.payload("PreToolUse", agent, map[string]any{"tool_name": "Bash", "tool_input": input}))
}

// prompt is what the prompt reminder says; Cursor has none.
func (e *compactionEnv) prompt(t *testing.T) string {
	t.Helper()
	event, part := "UserPromptSubmit", "hook prompt-notes"
	switch e.tool {
	case "claude":
		part = "cerne-prompt-notes"
	case "copilot":
		event = "userPromptSubmitted"
	}
	return runInstalled(t, e.bin, e.projDir, e.tool, event, part,
		e.payload(event, "", map[string]any{"prompt": promptSymptom}))
}

// compact runs what the tool runs when agent compacts and returns what the
// compaction hook printed for the summary.
func (e *compactionEnv) compact(t *testing.T, agent string) string {
	t.Helper()
	trigger := map[string]any{"trigger": "auto"}
	switch e.tool {
	case "claude":
		out := runInstalled(t, e.bin, e.projDir, e.tool, "PreCompact", "cerne-precompact", e.payload("PreCompact", agent, trigger))
		runInstalled(t, e.bin, e.projDir, e.tool, "SessionStart", "cerne-register-reminder",
			e.payload("SessionStart", agent, map[string]any{"source": "compact"}))
		return out
	case "codex":
		out := runInstalled(t, e.bin, e.projDir, e.tool, "PreCompact", "hook precompact", e.payload("PreCompact", agent, trigger))
		if agent == "" { // Codex starts no session for a subagent (N-0228)
			runInstalled(t, e.bin, e.projDir, e.tool, "SessionStart", "hook session-context",
				e.payload("SessionStart", "", map[string]any{"source": "compact"}))
		}
		return out
	case "cursor":
		return runInstalled(t, e.bin, e.projDir, e.tool, "preCompact", "hook precompact", e.payload("preCompact", "", trigger))
	}
	out := runInstalled(t, e.bin, e.projDir, e.tool, "preCompact", "hook precompact", e.payload("", agent, trigger))
	if agent == "" {
		claude := map[string]any{"session_id": e.sess, "cwd": e.projDir, "hook_event_name": "PreCompact", "trigger": "auto"}
		out += runInstalled(t, e.bin, e.projDir, "claude", "PreCompact", "cerne-precompact", claude)
	}
	return out
}

// wantShown fails for each of the marks that said does (want) or does not hold.
func wantShown(t *testing.T, when, said string, want bool, marks ...string) {
	t.Helper()
	for _, m := range marks {
		if strings.Contains(said, m) != want {
			t.Errorf("%s: %q shown = %v, want %v:\n%s", when, m, !want, want, said)
		}
	}
}

// reminderFixture is a project with one thing for each reminder: N-0001 by
// command, N-0002 by file, N-0003 by prompt, CV-0001 by command, CV-0002 by
// file and N-0099 in the opening list of the card it returns.
func reminderFixture(t *testing.T) (projDir, repoDir, card string) {
	t.Helper()
	projDir, _, repoDir = fileProject(t,
		[]string{"Vet rule", "bash:go vet"},
		[]string{"File rule", "edit:src/a.go"},
		[]string{"Webhook do cliente retorna timeout após deploy"},
	)
	for _, when := range []string{"bash:go vet", "edit:src/a.go"} {
		caveatNew(t, projDir, "Freeze of "+when, "--gist", "Wait for the release.", "--until", inDays(7), "--when", when)
	}
	card = newFeature(t, projDir, "Feature A", 1)
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0099", Title: "Card rule", State: domain.NoteActive, Informs: []string{card}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	blockSessionRefresh(t, projDir)
	return projDir, repoDir, card
}

const (
	reminderCommand = "go vet ./... ; cerne feature deliver F-0001 --mr u"
	reminderWrite   = "echo x > src/a.go"
)

// B-0199: after the main agent compacts, each reminder shows its note again,
// once, on the four tools, with and without work bound to the session; after a
// subagent compacts, only its file reminders come back and its summary gets
// none of the main agent's work.
func TestCompactionBringsTheRemindersBack(t *testing.T) {
	bin := builtCerne(t)
	for _, tool := range []string{"claude", "codex", "cursor", "copilot"} {
		for _, bound := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/bound=%v", tool, bound), func(t *testing.T) {
				projDir, repoDir, card := reminderFixture(t)
				installFor(t, projDir, tool)
				e := &compactionEnv{bin: bin, projDir: projDir, tool: tool, sess: "sess-a"}
				if bound {
					startBoundWork(t, projDir, repoDir, e.sess, "Fix the webhook")
				}
				t.Setenv("CERNE_SESSION", e.sess)
				round := func(when string, want bool) {
					t.Helper()
					wantShown(t, when+", command", e.shell(t, "", reminderCommand), want, "N-0001", "CV-0001", "cerne hint")
					wantShown(t, when+", write", e.shell(t, "", reminderWrite), want, "N-0002", "CV-0002")
					if tool != "cursor" {
						wantShown(t, when+", prompt", e.prompt(t), want, "N-0003")
					}
					var list strings.Builder
					printTaskIndex(&list, projDir, repoDir, card, "", true)
					// The repeated list names the id in one line: a note line
					// of its own is what "listed" means.
					if got := len(indexNoteLines(list.String())) > 0; got != want {
						t.Errorf("%s, card list: listed = %v, want %v:\n%s", when, got, want, list.String())
					}
				}
				round("first", true)
				round("repeat", false)
				if tool != "cursor" { // Cursor does not say who compacted
					wantShown(t, "subagent, first", e.shell(t, "a1", reminderWrite), true, "N-0002", "CV-0002")
					if out := e.compact(t, "a1"); out != "" {
						t.Errorf("the subagent's summary got the main agent's work:\n%s", out)
					}
					wantShown(t, "subagent, after its compaction", e.shell(t, "a1", reminderWrite), true, "N-0002", "CV-0002")
					round("main, after a subagent's compaction", false)
				}
				e.compact(t, "")
				e.compact(t, "") // PreCompact may run twice for one compaction
				round("after compaction", true)
				round("after compaction, repeat", false)
				if tool != "cursor" {
					wantShown(t, "subagent, after the main compaction", e.shell(t, "a1", reminderWrite), false, "N-0002", "CV-0002")
				}
			})
		}
	}
}

// B-0199: the clearing is fail-open: no cache folder and unsafe ids leave the
// compaction alone, with no output.
func TestCompactionClearingFailsOpen(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	kept := filepath.Join(cacheDir, "notes-seen")
	if err := os.MkdirAll(filepath.Join(cacheDir, "file-notes-seen"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(kept, "sess-a"), "N-0001\n")
	for name, payload := range map[string]string{
		"unsafe agent":   `{"session_id":"sess-a","agent_id":"x/../../notes-seen/sess-a","cwd":` + jsonString(projDir) + `}`,
		"unsafe session": `{"session_id":"../notes-seen/sess-a","cwd":` + jsonString(projDir) + `}`,
		"no project":     `{"session_id":"sess-a","cwd":` + jsonString(t.TempDir()) + `}`,
	} {
		if out, err := execCerneStdin(t, payload, "hook", "precompact"); err != nil || out != "" {
			t.Errorf("%s: %q, %v", name, out, err)
		}
		if _, err := os.Stat(filepath.Join(kept, "sess-a")); err != nil {
			t.Fatalf("%s removed the main agent's list: %v", name, err)
		}
	}
}
