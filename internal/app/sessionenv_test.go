package app

import (
	"os"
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
