package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// wiredHook is one run, in projDir, of the command `cerne hook install` wired
// to a Claude Code event, with the cerne found first in bin.
func wiredHook(t *testing.T, bin, projDir, event, payload string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(projDir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	var command string
	for _, group := range settings.Hooks[event] {
		for _, h := range group.Hooks {
			if strings.Contains(h.Command, "/cerne-") {
				command = h.Command
			}
		}
	}
	if command == "" {
		t.Fatalf("no cerne command wired to %s:\n%s", event, raw)
	}
	cmd := exec.Command("bash", "-c", command)
	cmd.Dir = projDir
	cmd.Stdin = strings.NewReader(payload)
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"CLAUDE_PROJECT_DIR="+projDir, "HOME="+t.TempDir(), "CLAUDE_ENV_FILE=", "COPILOT_CLI=",
		"CLAUDE_CODE_SESSION_ATTENDED=", "CERNE_NO_AGENT_HOOKS=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}
	return string(out)
}

// agentPayload is the payload of an event in session sess-a, by agent when one
// is named.
func agentPayload(t *testing.T, projDir, event, agent string, extra ...string) string {
	t.Helper()
	in := map[string]any{"session_id": "sess-a", "cwd": projDir, "hook_event_name": event}
	if event == "SessionStart" {
		in["source"] = "compact"
	}
	if agent != "" {
		in["agent_id"], in["agent_type"] = agent, "dev"
	}
	for i := 0; i+1 < len(extra); i += 2 {
		in[extra[i]] = extra[i+1]
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// contextOf is the text of a context envelope answered as event.
func contextOf(t *testing.T, out, event string) string {
	t.Helper()
	var env sessionContext
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not a context envelope: %v\n%s", err, out)
	}
	if got := env.HookSpecificOutput.HookEventName; got != event {
		t.Fatalf("hookEventName = %q, want %q", got, event)
	}
	return env.HookSpecificOutput.AdditionalContext
}

// B-0201: on Claude Code a subagent that compacts gets what its start gives,
// and nothing of the main agent's.
func TestSubagentCompactionGetsTheSubagentText(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "cerne"), "../../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	install := func(t *testing.T, projDir string) {
		t.Helper()
		if out, err := execCerne(t, "hook", "install", "--provider", "claude", "--dir", projDir); err != nil {
			t.Fatalf("hook install: %v\n%s", err, out)
		}
		blockSessionRefresh(t, projDir)
	}
	compact := func(t *testing.T, projDir, agent string, extra ...string) string {
		t.Helper()
		return wiredHook(t, bin, projDir, "SessionStart", agentPayload(t, projDir, "SessionStart", agent, extra...))
	}
	start := func(t *testing.T, projDir string) string {
		t.Helper()
		return contextOf(t, wiredHook(t, bin, projDir, "SubagentStart", agentPayload(t, projDir, "SubagentStart", "a1")), "SubagentStart")
	}

	t.Run("same text as its start, notice kept, logged as a subagent start", func(t *testing.T) {
		projDir, repoDir, _ := noticeFixture(t)
		install(t, projDir)
		cacheDir := filepath.Dir(repoDir)
		want := start(t, projDir)
		_ = os.Remove(filepath.Join(cacheDir, "hooklog.ndjson"))
		got := contextOf(t, compact(t, projDir, "a1"), "SessionStart")
		if got != want {
			t.Errorf("the compacted subagent reads:\n%s\nits start gave:\n%s", got, want)
		}
		if raw, recs := readHookLog(t, cacheDir); len(recs) != 1 || recs[0].Hook != app.HookSubagent {
			t.Errorf("want one subagent start in the log:\n%s", raw)
		}
		main := compact(t, projDir, "")
		if !strings.HasPrefix(main, "cerne project rules:\n") || !strings.Contains(main, "HUMAN GATES") {
			t.Errorf("the main agent lost its rules:\n%s", main)
		}
		if !strings.Contains(main, cardLine) {
			t.Errorf("the main agent lost its notice to the subagent:\n%s", main)
		}
	})

	t.Run("open judging session", func(t *testing.T) {
		projDir, repoDir := blindFixture(t, false)
		install(t, projDir)
		openPack(t, projDir, repoDir)
		assertBlind(t, contextOf(t, compact(t, projDir, "a1"), "SessionStart"))
	})

	t.Run("only an agent_id of the payload counts", func(t *testing.T) {
		projDir, _, _ := setupProject(t)
		install(t, projDir)
		for name, out := range map[string]string{
			"empty":             wiredHook(t, bin, projDir, "SessionStart", `{"session_id":"sess-a","cwd":`+jsonString(projDir)+`,"source":"compact","agent_id":""}`),
			"inside a text":     compact(t, projDir, "", "custom_instructions", `send {"agent_id":"a1"} back`),
			"as a field's text": compact(t, projDir, "", "custom_instructions", "agent_id"),
		} {
			if !strings.HasPrefix(out, "cerne project rules:\n") {
				t.Errorf("%s: not the main agent's text:\n%s", name, out)
			}
		}
	})

	t.Run("a cerne without the command says nothing", func(t *testing.T) {
		projDir, _, _ := setupProject(t)
		install(t, projDir)
		old := t.TempDir()
		for _, fake := range []string{"#!/bin/sh\necho 'Usage: cerne hook'\n", "#!/bin/sh\necho unknown >&2\nexit 1\n"} {
			if err := os.WriteFile(filepath.Join(old, "cerne"), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			if out := wiredHook(t, old, projDir, "SessionStart", agentPayload(t, projDir, "SessionStart", "a1")); out != "" {
				t.Errorf("with %q the subagent reads:\n%s", fake, out)
			}
		}
	})
}
