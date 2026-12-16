package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCurrentSession covers the resolver logic (F-0525 crit. 1 and crit. 5).
// F-0525 crit. 1
func TestCurrentSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "CERNE_SESSION wins when both set",
			env: map[string]string{
				"CERNE_SESSION":          "aaaaaa00-1111-2222-3333-444444444444",
				"CURSOR_AGENT":           "1",
				"CURSOR_CONVERSATION_ID": "bbbbbb00-1111-2222-3333-444444444444",
			},
			want: "aaaaaa00-1111-2222-3333-444444444444",
		},
		{
			name: "falls back to CURSOR_CONVERSATION_ID when CURSOR_AGENT=1 and CERNE_SESSION empty",
			env: map[string]string{
				"CERNE_SESSION":          "",
				"CURSOR_AGENT":           "1",
				"CURSOR_CONVERSATION_ID": "bbbbbb00-1111-2222-3333-444444444444",
			},
			want: "bbbbbb00-1111-2222-3333-444444444444",
		},
		{
			name: "ignores CURSOR_CONVERSATION_ID without CURSOR_AGENT=1",
			env: map[string]string{
				"CERNE_SESSION":          "",
				"CURSOR_AGENT":           "",
				"CURSOR_CONVERSATION_ID": "bbbbbb00-1111-2222-3333-444444444444",
			},
			want: "",
		},
		{
			name: "empty when nothing set",
			env:  map[string]string{"CERNE_SESSION": "", "CURSOR_AGENT": "", "CURSOR_CONVERSATION_ID": ""},
			want: "",
		},
		{
			name: "rejects traversal in CERNE_SESSION",
			env: map[string]string{
				"CERNE_SESSION": "../escape",
			},
			want: "",
		},
		{
			name: "rejects path separator in CERNE_SESSION",
			env: map[string]string{
				"CERNE_SESSION": "a/b",
			},
			want: "",
		},
		{
			name: "rejects backslash in CERNE_SESSION",
			env: map[string]string{
				"CERNE_SESSION": `a\b`,
			},
			want: "",
		},
		{
			name: "rejects dot in CERNE_SESSION",
			env: map[string]string{
				"CERNE_SESSION": ".",
			},
			want: "",
		},
		{
			name: "rejects traversal in CURSOR_CONVERSATION_ID",
			env: map[string]string{
				"CURSOR_AGENT":           "1",
				"CURSOR_CONVERSATION_ID": "../escape",
			},
			want: "",
		},
		{
			name: "rejects path separator in CURSOR_CONVERSATION_ID",
			env: map[string]string{
				"CURSOR_AGENT":           "1",
				"CURSOR_CONVERSATION_ID": "a/b",
			},
			want: "",
		},
		{
			name: "rejects dot-dot in CURSOR_CONVERSATION_ID",
			env: map[string]string{
				"CURSOR_AGENT":           "1",
				"CURSOR_CONVERSATION_ID": "..",
			},
			want: "",
		},
		{
			name: "valid UUID as CURSOR_CONVERSATION_ID in Cursor shell",
			env: map[string]string{
				"CERNE_SESSION":          "",
				"CURSOR_AGENT":           "1",
				"CURSOR_CONVERSATION_ID": "98fdb738-ae20-43e9-b08b-1ac04f1b6f52",
			},
			want: "98fdb738-ae20-43e9-b08b-1ac04f1b6f52",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A key a case leaves out is unset, not the host's (an agent
			// shell exports CERNE_SESSION).
			for _, k := range []string{"CERNE_SESSION", "CURSOR_AGENT", "CURSOR_CONVERSATION_ID", "CLAUDE_CODE_SESSION_ID"} {
				t.Setenv(k, "")
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			got := CurrentSession()
			if got != tc.want {
				t.Errorf("CurrentSession() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestCurrentSessionTestMainClearsConversationID proves that TestMain already
// unsets CURSOR_CONVERSATION_ID so tests are hermetic when run from a Cursor
// agent shell. F-0525 crit. 5
func TestCurrentSessionTestMainClearsConversationID(t *testing.T) { // F-0525 crit. 5
	if v := os.Getenv("CURSOR_CONVERSATION_ID"); v != "" {
		t.Errorf("CURSOR_CONVERSATION_ID = %q; TestMain must unset it for hermetic tests", v)
	}
}

// TestClaudeSession (F-0588 crit. 2, 3): a shell whose SessionStart hook did
// not export CERNE_SESSION still names its session through Claude Code's own
// CLAUDE_CODE_SESSION_ID, ahead of Cursor's id; CERNE_SESSION keeps the lead
// and an unsafe id is ignored, as CERNE_SESSION's is.
func TestClaudeSession(t *testing.T) { // F-0588 crit. 2, crit. 3
	const hook, claude, cursor = "aaaaaa00-1111-2222-3333-444444444444", "cccccc00-1111-2222-3333-444444444444", "bbbbbb00-1111-2222-3333-444444444444"
	for _, tc := range []struct {
		name         string
		env          map[string]string
		wantClaude   string // ClaudeSession
		wantSessions string // CurrentSession
	}{
		{"CLAUDE_CODE_SESSION_ID without CERNE_SESSION", map[string]string{"CLAUDE_CODE_SESSION_ID": claude}, claude, claude},
		{"CERNE_SESSION wins", map[string]string{"CERNE_SESSION": hook, "CLAUDE_CODE_SESSION_ID": claude}, hook, hook},
		{"Claude Code's id before Cursor's", map[string]string{"CLAUDE_CODE_SESSION_ID": claude, "CURSOR_AGENT": "1", "CURSOR_CONVERSATION_ID": cursor}, claude, claude},
		{"an unsafe CLAUDE_CODE_SESSION_ID is ignored", map[string]string{"CLAUDE_CODE_SESSION_ID": "../escape"}, "", ""},
		{"an unsafe CLAUDE_CODE_SESSION_ID leaves Cursor's", map[string]string{"CLAUDE_CODE_SESSION_ID": "a/b", "CURSOR_AGENT": "1", "CURSOR_CONVERSATION_ID": cursor}, "", cursor},
		{"an unsafe CERNE_SESSION leaves Claude Code's", map[string]string{"CERNE_SESSION": "a/b", "CLAUDE_CODE_SESSION_ID": claude}, claude, claude},
		{"nothing set", nil, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"CERNE_SESSION", "CURSOR_AGENT", "CURSOR_CONVERSATION_ID", "CLAUDE_CODE_SESSION_ID"} {
				t.Setenv(k, "")
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := ClaudeSession(); got != tc.wantClaude {
				t.Errorf("ClaudeSession() = %q, want %q", got, tc.wantClaude)
			}
			if got := CurrentSession(); got != tc.wantSessions {
				t.Errorf("CurrentSession() = %q, want %q", got, tc.wantSessions)
			}
		})
	}
}

// TestMissingSessionNotice (F-0588 crit. 4, 6): a Claude Code agent shell
// without CERNE_SESSION gets one line naming the cause and the fix, saying
// whether the author was recovered through CLAUDE_CODE_SESSION_ID or stays
// unknown; a shell with CERNE_SESSION, a human or a shell that is not Claude
// Code's gets none.
func TestMissingSessionNotice(t *testing.T) { // F-0588 crit. 4, crit. 6
	for _, tc := range []struct {
		name string
		env  map[string]string
		want []string // substrings; nil for no line
	}{
		{"recovered through Claude Code's id", map[string]string{"CLAUDECODE": "1", "CERNE_ACTOR": "agent", "CLAUDE_CODE_SESSION_ID": "s1"},
			[]string{"CERNE_SESSION", "SessionStart hook", "cerne-register-reminder.sh", "PATH", "CLAUDE_CODE_SESSION_ID", "`cerne hook install` on the default branch", "commit .claude/", "new session"}},
		{"no session at all: unknown", map[string]string{"CLAUDECODE": "1", "CERNE_ACTOR": "agent:me@box"},
			[]string{"CERNE_SESSION", "unknown", "`cerne hook install` on the default branch"}},
		{"CLAUDECODE alone makes the agent", map[string]string{"CLAUDECODE": "1"}, []string{"CERNE_SESSION"}},
		{"an unsafe CERNE_SESSION is none", map[string]string{"CLAUDECODE": "1", "CERNE_ACTOR": "agent", "CERNE_SESSION": "a/b", "CLAUDE_CODE_SESSION_ID": "s1"},
			[]string{"CERNE_SESSION", "CLAUDE_CODE_SESSION_ID"}},
		{"CERNE_SESSION set", map[string]string{"CLAUDECODE": "1", "CERNE_ACTOR": "agent", "CERNE_SESSION": "s1"}, nil},
		{"a human", map[string]string{"CLAUDECODE": "1", "CERNE_ACTOR": "human"}, nil},
		{"not a Claude Code shell", map[string]string{"CERNE_ACTOR": "agent", "CURSOR_AGENT": "1"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"CERNE_SESSION", "CERNE_ACTOR", "CLAUDECODE", "CURSOR_AGENT", "CLAUDE_CODE_SESSION_ID"} {
				t.Setenv(k, "")
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			got := MissingSessionNotice()
			if tc.want == nil {
				if got != "" {
					t.Fatalf("MissingSessionNotice() = %q, want none", got)
				}
				return
			}
			if strings.Contains(got, "\n") {
				t.Errorf("notice spans lines: %q", got)
			}
			// The line is printed in other projects' sessions, where an id is
			// theirs (and cerne demo reads the first one in a step's output).
			if id := regexp.MustCompile(`\b[A-Z]+-[0-9]{4}\b`).FindString(got); id != "" {
				t.Errorf("notice names entity id %s: %q", id, got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("MissingSessionNotice() = %q, missing %q", got, w)
				}
			}
		})
	}
}

// Synthetic ids of a Copilot session: its folder, a subagent's agentId and
// the native id of the subagent's shell.
const (
	cpFolder = "11111111-1111-4111-8111-111111111111"
	cpAgent  = "22222222-2222-4222-8222-222222222222"
	cpNative = "33333333-3333-4333-8333-333333333333"
)

// copilotEnv sets up a Copilot agent shell whose home holds one session,
// folder, with the events lines, and returns the home. The shell's own id is
// shellID; nothing of the Claude Code or Cursor shells is set.
func copilotEnv(t *testing.T, folder, shellID string, events ...string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "session-state", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(strings.Join(events, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"CERNE_SESSION", "CLAUDE_CODE_SESSION_ID", "CURSOR_AGENT", "CURSOR_CONVERSATION_ID", "CLAUDECODE"} {
		t.Setenv(k, "")
	}
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("COPILOT_HOME", home)
	t.Setenv("COPILOT_AGENT_SESSION_ID", shellID)
	return home
}

// cpSubCall is the tool.execution_start of cmd by the subagent of cpAgent.
func cpSubCall(cmd, model string) string {
	return `{"type":"tool.execution_start","agentId":"` + cpAgent + `","data":{"toolCallId":"s1","toolName":"bash","arguments":{"command":"` + cmd + `"},"model":"` + model + `","ownerNativeSessionId":"` + cpNative + `"}}`
}

// F-0628 crit. 1, 2, 3, 4
func TestCurrentSessionCopilot(t *testing.T) {
	t.Run("a folder the home lists is the session", func(t *testing.T) {
		copilotEnv(t, cpFolder, cpFolder, `{"type":"session.start","data":{}}`)
		if got := CurrentSession(); got != cpFolder {
			t.Fatalf("CurrentSession() = %q, want %q", got, cpFolder)
		}
	})
	t.Run("a subagent's native id resolves to its parent's folder", func(t *testing.T) {
		copilotEnv(t, cpFolder, cpNative, cpSubCall("cerne push", "model-sub"))
		if got := CurrentSession(); got != cpFolder {
			t.Fatalf("CurrentSession() = %q, want %q", got, cpFolder)
		}
	})
	t.Run("a native id found nowhere is its own session", func(t *testing.T) {
		copilotEnv(t, cpFolder, cpNative, `{"type":"session.start","data":{}}`)
		if got := CurrentSession(); got != cpNative {
			t.Fatalf("CurrentSession() = %q, want %q", got, cpNative)
		}
	})
	t.Run("an empty or unsafe id gives nothing and reads no disk", func(t *testing.T) {
		for _, id := range []string{"", "../x", "a/b", "x.y"} {
			// x.y has a folder: only the guard before the disk keeps it out.
			home := copilotEnv(t, "x.y", id, `{"type":"session.start","data":{}}`)
			if got := CurrentSession(); got != "" {
				t.Errorf("id %q: CurrentSession() = %q, want empty", id, got)
			}
			if err := os.Chmod(filepath.Join(home, "session-state"), 0o000); err != nil {
				t.Fatal(err)
			}
			if got := CurrentSession(); got != "" {
				t.Errorf("id %q, unreadable home: CurrentSession() = %q, want empty", id, got)
			}
			os.Chmod(filepath.Join(home, "session-state"), 0o755)
		}
	})
	t.Run("without COPILOT_CLI=1 there is no session", func(t *testing.T) {
		copilotEnv(t, cpFolder, cpFolder, `{}`)
		t.Setenv("COPILOT_CLI", "")
		if got := CurrentSession(); got != "" {
			t.Fatalf("CurrentSession() = %q, want empty", got)
		}
	})
	t.Run("Claude Code and Cursor come first", func(t *testing.T) {
		copilotEnv(t, cpFolder, cpFolder, `{}`)
		t.Setenv("CERNE_SESSION", "claude-1")
		if got := CurrentSession(); got != "claude-1" {
			t.Errorf("CERNE_SESSION: got %q", got)
		}
		t.Setenv("CERNE_SESSION", "")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "claude-2")
		if got := CurrentSession(); got != "claude-2" {
			t.Errorf("CLAUDE_CODE_SESSION_ID: got %q", got)
		}
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("CURSOR_AGENT", "1")
		t.Setenv("CURSOR_CONVERSATION_ID", "cursor-1")
		if got := CurrentSession(); got != "cursor-1" {
			t.Errorf("Cursor: got %q", got)
		}
	})
}
