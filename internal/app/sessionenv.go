package app

import "os"

// ClaudeSession is the Claude Code session this shell runs in (F-0588):
// CERNE_SESSION, which cerne's SessionStart hook exports, when set and safe;
// else CLAUDE_CODE_SESSION_ID, which Claude Code itself puts in its Bash
// tool's shell, subagents' included, with the same id (seen in Claude Code
// 2.1.335, 2026-12-07; undocumented — if it goes, the hook's word is the only
// one again). A hook that never ran cerne (one from before F-0428, without
// cerne on its PATH) leaves only the second. "" when neither names a session.
//
// The Claude Code transcript readers (docauthor.go, costcmd.go) use it
// directly, never CurrentSession: Cursor transcripts do not carry the
// tool_use/usage schema that cost.AuthorModel expects.
func ClaudeSession() string {
	for _, k := range []string{"CERNE_SESSION", "CLAUDE_CODE_SESSION_ID"} {
		if s := os.Getenv(k); s != "" && safeSessionID(s) == nil {
			return s
		}
	}
	return ""
}

// CurrentSession resolves the agent session identity for War Room, channel,
// work/handoff and parallel-guard commands (F-0525): ClaudeSession when it
// names one (F-0588); in a Cursor agent shell (CURSOR_AGENT=1) without it,
// CURSOR_CONVERSATION_ID when set and safe; "" otherwise.
func CurrentSession() string {
	if s := ClaudeSession(); s != "" {
		return s
	}
	if os.Getenv("CURSOR_AGENT") == "1" {
		if s := os.Getenv("CURSOR_CONVERSATION_ID"); s != "" && safeSessionID(s) == nil {
			return s
		}
	}
	return ""
}
