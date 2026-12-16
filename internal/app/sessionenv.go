package app

import (
	"os"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// ClaudeSession is the Claude Code session this shell runs in (F-0588):
// CERNE_SESSION, which cerne's SessionStart hook exports, when set and safe;
// else CLAUDE_CODE_SESSION_ID, which Claude Code itself puts in its Bash
// tool's shell, subagents' included, with the same id (seen in Claude Code
// 2.1.335, 2026-12-07; undocumented — if it goes, the hook's word is the only
// one again). A hook that never ran cerne (one from before F-0428, without
// cerne on its PATH) leaves only the second. "" when neither names a session.
//
// docAuthor and the write mark (docauthor.go) use it directly, never
// CurrentSession: Cursor transcripts do not carry the tool_use/usage schema
// that cost.AuthorModel expects.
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

// SessionNotice receives MissingSessionNotice's line when an agent's doc
// write resolves its author (F-0588). The CLI prints it on stderr, once per
// command; under cerne ui, and outside the CLI, it is nil and nothing is
// printed.
var SessionNotice func(line string)

// MissingSessionNotice is the line that tells an agent in a Claude Code shell
// (CLAUDECODE=1) with no usable CERNE_SESSION why, and how to fix it
// (F-0588): the SessionStart hook that exports it did not run cerne, and a
// hook that cannot run cerne cannot warn about itself either. It says whether
// the session was recovered through CLAUDE_CODE_SESSION_ID or doc authors
// stay unknown. "" when a safe CERNE_SESSION is set, the shell is not Claude
// Code's or the actor is not an agent.
func MissingSessionNotice() string {
	if s := os.Getenv("CERNE_SESSION"); (s != "" && safeSessionID(s) == nil) || os.Getenv("CLAUDECODE") != "1" || !isAgentActor(actorEnv()) {
		return ""
	}
	meanwhile := "doc authors are recorded as unknown until then"
	if ClaudeSession() != "" {
		meanwhile = "cerne reads the session from CLAUDE_CODE_SESSION_ID meanwhile, but the hook's session start (rules, channel, out-of-date check) did not run"
	}
	return "cerne: no CERNE_SESSION in this Claude Code shell: the project's SessionStart hook did not run cerne " +
		"(no hook installed, or an old .claude/hooks/cerne-register-reminder.sh that exits when cerne is not on the hook's PATH, as in the Claude desktop app); " +
		meanwhile + ". Fix: run `cerne hook install` on the default branch, commit .claude/, and start a new session."
}

// CopilotTrustNotice is the line for an agent shell of the Copilot (F-0638)
// in a project with .github/hooks/cerne.json whose folder the Copilot does not
// list in trustedFolders: the cerne hooks did not run in this session. The
// caller gates on the shell and on a live Copilot layer; "" when the folder is
// trusted or unknown, or the hooks file is not there. Read-only.
func CopilotTrustNotice(projDir string) string {
	if hooks.CopilotHooksState(projDir) == hooks.FileMissing {
		return ""
	}
	home, _ := os.UserHomeDir()
	if state, _ := hooks.CopilotTrust(projDir, hooks.CopilotHomeDir(home)); state != hooks.TrustUntrusted {
		return ""
	}
	// The fix comes first, within 80 characters: a narrow agent pane cuts the
	// line there (F-0638, Gauntlet round 1).
	return `cerne: Copilot does not trust this folder. Fix: "Always trust" it in the app. ` +
		"The cerne hooks did not run in this session (live board, work gate, session binding, end-of-turn reminder): " +
		"the folder is not in trustedFolders. In the Copilot CLI, pick the option of the trust prompt that remembers the folder for future sessions."
}
