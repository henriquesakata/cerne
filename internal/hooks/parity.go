package hooks

import "strings"

// Provider parity matrix (F-0174, criterion 6): the single source of truth
// for which capability each provider install covers. The committed
// docs/provider-parity.md is GENERATED from this table (golden-tested), so
// the published matrix can never drift from what `cerne hook install`
// actually does. Research provenance: R-0035 (Codex), R-0036 (Gemini),
// R-0037 (Cursor), R-0184 (Droid).

// ParityRow is one capability line: what each provider install delivers.
// Exported for the harness inventory (F-0251), which renders the same table —
// no second source of truth.
type ParityRow struct {
	Capability string
	Claude     string
	Cursor     string
	Codex      string
	Gemini     string
	Copilot    string
	Droid      string
}

// For returns the row's value for one provider ("" for unknown).
func (r ParityRow) For(p Provider) string {
	switch p {
	case ProviderClaude:
		return r.Claude
	case ProviderCursor:
		return r.Cursor
	case ProviderCodex:
		return r.Codex
	case ProviderGemini:
		return r.Gemini
	case ProviderCopilot:
		return r.Copilot
	case ProviderDroid:
		return r.Droid
	}
	return ""
}

// Degraded reports whether the value marks a capability the provider surface
// cannot host, with the reason after the marker.
func (r ParityRow) Degraded(p Provider) (bool, string) {
	v := r.For(p)
	if strings.HasPrefix(v, degraded) {
		return true, strings.TrimPrefix(strings.TrimPrefix(v, degraded), ": ")
	}
	return false, ""
}

// Unsupported reports whether the value says the agent does not get the
// capability, and why: degraded, not delivered or no plugin. Wider than
// Degraded, which also asks the install for a skipped line and the probes for
// evidence. NotApplicable is neither: the capability does not exist there.
func (r ParityRow) Unsupported(p Provider) (bool, string) {
	if deg, reason := r.Degraded(p); deg {
		return true, reason
	}
	v := r.For(p)
	if reason, ok := strings.CutPrefix(v, "not delivered: "); ok {
		return true, reason
	}
	if v == noPlugin {
		return true, v
	}
	return false, ""
}

// GuideCondition is what the provider's official docs say about loading the
// delivered authoring guide (R-0064 Codex, R-0065 Gemini, R-0066 Cursor). It is
// a documented condition, never a claim that the agent loaded it: cerne cannot
// verify that. One source for the install output, the matrix and the docs.
func GuideCondition(p Provider) string {
	switch p {
	case ProviderClaude:
		return "Claude Code loads project skills automatically"
	case ProviderCursor:
		return "Cursor documents project skills as loaded automatically; no setting documented"
	case ProviderCodex:
		return "Codex documents automatic detection of .agents/skills; no setting documented, restart Codex if the skill does not appear"
	case ProviderGemini:
		return "Gemini CLI discovers it at session start only while the skill is enabled (check /skills list, /skills enable cerne-authoring) and asks your consent when the agent activates it"
	case ProviderCopilot:
		return "Copilot documents project skills in .github/skills, .claude/skills and .agents/skills as available to its CLI, VS Code agent mode and cloud agent, and loads the first copy it finds; the skill is invoked by the agent when its description matches"
	case ProviderDroid:
		return "Droid documents .agents/skills as a compatibility path for project skills and reads AGENTS.md from the working folder up to the git root; check /skills if the skill does not appear"
	}
	return ""
}

// ParityRows returns the full F-0174 matrix, in table order.
func ParityRows() []ParityRow {
	out := make([]ParityRow, len(parityTable))
	copy(out, parityTable)
	return out
}

// degraded marks a capability the provider surface cannot host (or that
// awaits live validation) — mirrored by a StatusSkipped result at install.
const degraded = "degraded"

// EveryHarness marks a capability the CLI delivers on its own stdout (F-0426):
// no install, no hook, the same on every provider — never an install gap.
const EveryHarness = "CLI output (every harness)"

// NotApplicable marks a capability that does not exist for a provider — never
// an install gap.
const NotApplicable = "n/a"

// noPlugin marks an agent cerne ships no plugin for.
const noPlugin = "no plugin shipped"

var parityTable = []ParityRow{
	{
		Capability: "Static registration rules (floor)",
		Claude:     "SessionStart script (cerne-register-reminder.sh)",
		Cursor:     ".cursor/rules/cerne.mdc (alwaysApply)",
		Codex:      "native AGENTS.md chain — no asset needed",
		Gemini:     "GEMINI.md/context.fileName — plus SessionStart hook",
		Copilot:    ".github/instructions/cerne.instructions.md (applyTo **, excludeAgent: \"code-review\") — own file, copilot-instructions.md untouched; Copilot code review is left out and gets .github/instructions/cerne-review.instructions.md, which checks the PR against the card's criteria",
		Droid:      "native AGENTS.md/CLAUDE.md chain — no asset needed",
	},
	{
		Capability: "Live board at session start",
		Claude:     "SessionStart hook (project-owned or session-context)",
		Cursor:     "sessionStart hook → additional_context",
		Codex:      "SessionStart hook → additionalContext",
		Gemini:     "SessionStart hook → additionalContext",
		Copilot:    "sessionStart hook → top-level additionalContext (.github/hooks/cerne.json)",
		Droid:      "SessionStart hook → additionalContext (.factory/settings.json)",
	},
	{
		Capability: "Work gate (deny unregistered edits)",
		Claude:     "PreToolUse deny (cerne-work-gate.sh)",
		Cursor:     "preToolUse Write → cerne hook work-gate in .cursor/hooks.json (dedup per call when Third-Party Imports also runs .claude hooks)",
		Codex:      "PreToolUse deny, matcher Edit|Write",
		Gemini:     "BeforeTool deny, matcher write_file|replace",
		Copilot:    "preToolUse deny, matcher create|edit|apply_patch → top-level permissionDecision (cloud agent reads bash only and treats ask as deny; the gate only denies)",
		Droid:      "PreToolUse deny, matcher Edit|Create|ApplyPatch, Claude's envelope; an ApplyPatch names its files in the patch text",
	},
	{
		Capability: "Session→work binding",
		Claude:     "PostToolUse + PostToolUseFailure, matcher Bash (cerne-work-bind.sh)",
		Cursor:     "postToolUse Shell → cerne hook bind-work in .cursor/hooks.json (dedup when mixed)",
		Codex:      "PostToolUse, matcher Bash",
		Gemini:     "AfterTool, matcher run_shell_command (--format gemini)",
		Copilot:    "postToolUse, matcher bash (toolResult, --format copilot)",
		Droid:      "PostToolUse, matcher Execute (--format droid)",
	},
	{
		// F-0426: the guidance rides the command's stdout, no hook needed.
		Capability: "Lifecycle guidance (feature new/start, idea promote)",
		Claude:     EveryHarness,
		Cursor:     EveryHarness,
		Codex:      EveryHarness,
		Gemini:     EveryHarness,
		Copilot:    EveryHarness,
		Droid:      EveryHarness,
	},
	{
		Capability: "Provenance reminder",
		Claude:     "PostToolUse/Bash (provenance)",
		Cursor:     "postToolUse Shell → cerne hook provenance in .cursor/hooks.json",
		Codex:      "PostToolUse, matcher Bash",
		Gemini:     degraded + ": AfterTool context envelope pending live validation",
		Copilot:    "postToolUse/bash → top-level additionalContext",
		Droid:      "PostToolUse, matcher Execute",
	},
	{
		Capability: "Stop closeout",
		Claude:     "Stop hook (cerne-stop-closeout.sh)",
		Cursor:     "stop → cerne hook stop-check in .cursor/hooks.json → followup_message, completed turns only",
		Codex:      "Stop hook → cerne hook stop-check --format codex → {\"decision\":\"block\",\"reason\":…}: the reason continues the turn once, as a user message; silent on stop_hook_active; a channel message and, after a compaction, the handoff line go in the same block (B-0145; closeout probed on codex-cli 0.169.0 exec and app-server with no model; the TUI is not driven)",
		Gemini:     degraded + ": AfterAgent forces a retry — deferred",
		Copilot:    "agentStop → cerne hook stop-check --format copilot → {\"decision\":\"block\",\"reason\":…}; the reason comes back as the next prompt, the stop_hook_active call stays silent, a subagent's agentStop is silent (probed live on Copilot CLI 1.0.128, 2026-12-16; the closeout also on app 1.8.0, on 2026-12-18, F-0648)",
		Droid:      "Stop hook (documented envelope, not validated live)",
	},
	{
		Capability: "Incomplete card reminder (end of turn)",
		Claude:     "Stop hook (cerne-stop-closeout.sh) → additionalContext; once per set of incomplete cards",
		Cursor:     "stop → cerne hook stop-check in .cursor/hooks.json → followup_message, completed turns only",
		Codex:      "Stop hook → cerne hook stop-check --format codex, the same block as the Stop closeout; silent on stop_hook_active (B-0145)",
		Gemini:     degraded + ": AfterAgent forces a retry — deferred",
		Copilot:    "agentStop → cerne hook stop-check --format copilot → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout (F-0625); silent on stop_hook_active",
		Droid:      "Stop hook (documented envelope, not validated live)",
	},
	{
		Capability: "Work reminder (end of turn)",
		Claude:     "Stop hook (cerne hook stop-check) → additionalContext; a session bound to no work, whose turn made more than two tool calls or an edit, once per session (F-0614)",
		Cursor:     "not delivered: Cursor's stop hook runs cerne hook stop-check, which answers it with the closeout only; the three reminders skip a Cursor payload",
		Codex:      "Stop hook → cerne hook stop-check --format codex → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout; the turn is read from the session's rollout (completed items, its subagents' included); the reminder costs one more model step in the same turn; probed without a model on codex-cli 0.169.0 exec and app-server; the TUI is not driven (F-0707)",
		Gemini:     "not delivered: the install wires no end-of-turn hook for Gemini (AfterAgent is deferred, see Stop closeout)",
		Copilot:    "agentStop → cerne hook stop-check --format copilot → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout; the turn is read from the session's events.jsonl, and the reminder costs one premium request; verified live on Copilot CLI 1.0.127, 2026-12-18 and app 1.8.0; not run on VS Code or the cloud agent (F-0648)",
		Droid:      "Stop hook → cerne hook stop-check (default format): the reminder reads the payload's transcript_path with the Claude Code transcript reader; Droid's transcript format is not proven to match, so it may never fire — not validated live",
	},
	{
		Capability: "Research reminder (end of turn)",
		Claude:     "Stop hook (cerne hook stop-check) → additionalContext; three or more WebSearch/WebFetch calls and no research recorded, once per session (F-0548)",
		Cursor:     "not delivered: Cursor's stop hook runs cerne hook stop-check, which answers it with the closeout only; the three reminders skip a Cursor payload",
		Codex:      "Stop hook → cerne hook stop-check --format codex → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout; counts the web searches in the session's rollout; not probed in code mode; the reminder costs one more model step in the same turn; probed without a model on codex-cli 0.169.0 exec and app-server; the TUI is not driven (F-0707)",
		Gemini:     "not delivered: the install wires no end-of-turn hook for Gemini (AfterAgent is deferred, see Stop closeout)",
		Copilot:    "agentStop → cerne hook stop-check --format copilot → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout; counts web_search/web_fetch in the session's events.jsonl, and the reminder costs one premium request; verified live on Copilot CLI 1.0.127, 2026-12-18 and app 1.8.0; not run on VS Code or the cloud agent (F-0648)",
		Droid:      "Stop hook → cerne hook stop-check (default format): the reminder reads the payload's transcript_path with the Claude Code transcript reader; Droid's transcript format is not proven to match, so it may never fire — not validated live",
	},
	{
		Capability: "Findings reminder (end of turn)",
		Claude:     "Stop hook (cerne hook stop-check) → additionalContext; a session bound to a W- with an empty log after five tool calls, once per session and W- (F-0635)",
		Cursor:     "not delivered: Cursor's stop hook runs cerne hook stop-check, which answers it with the closeout only; the three reminders skip a Cursor payload",
		Codex:      "Stop hook → cerne hook stop-check --format codex → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout; the turn is read from the session's rollout (completed items, its subagents' included); the reminder costs one more model step in the same turn; probed without a model on codex-cli 0.169.0 exec and app-server; the TUI is not driven (F-0707)",
		Gemini:     "not delivered: the install wires no end-of-turn hook for Gemini (AfterAgent is deferred, see Stop closeout)",
		Copilot:    "agentStop → cerne hook stop-check --format copilot → {\"decision\":\"block\",\"reason\":…}, the same block as the Stop closeout; the turn is read from the session's events.jsonl, and the reminder costs one premium request; verified live on Copilot CLI 1.0.127, 2026-12-18 and app 1.8.0; not run on VS Code or the cloud agent (F-0648)",
		Droid:      "Stop hook → cerne hook stop-check (default format): the reminder reads the payload's transcript_path with the Claude Code transcript reader; Droid's transcript format is not proven to match, so it may never fire — not validated live",
	},
	{
		Capability: "Handoff code through compaction",
		Claude:     "PreCompact hook (cerne-precompact.sh) + SessionStart source=compact",
		Cursor:     "preCompact → cerne hook precompact in .cursor/hooks.json (silent, records the compaction) + additional_context resume on the first postToolUse of a shell command or an edit after it (postToolUse Shell|Write, F-0525)",
		Codex:      "PreCompact → cerne hook precompact --format codex (records only: Codex passes a PreCompact hook's output to neither the summary nor the model) + SessionStart source=compact → additionalContext right after the summary, once: the W- or card, its task and out-of-scope items, the last HO- and cerne context <id> (probed on codex-cli 0.169.0 exec and app-server; the TUI is not driven)",
		Gemini:     degraded + ": no compaction hook",
		Copilot:    "preCompact → cerne hook precompact --format copilot (silent, records the compaction); the first postToolUse of a shell command or an edit after it (matchers bash and create|edit|apply_patch) carries the resume text with the W- and the last HO-, and a turn with neither gets the compaction line on its end-of-turn block (probed live on Copilot CLI 1.0.128, 2026-12-16)",
		Droid:      degraded + ": PreCompact output not validated live — not wired",
	},
	{
		Capability: "Notes matching the prompt (B-0020)",
		Claude:     "UserPromptSubmit hook (cerne-prompt-notes.sh) → additionalContext",
		Cursor:     degraded + ": no verified prompt-submit hook that adds context",
		Codex:      "UserPromptSubmit hook (prompt-notes) → additionalContext (F-0491)",
		Gemini:     degraded + ": prompt-submit event not verified here — not wired",
		Copilot:    "userPromptSubmitted → cerne hook prompt-notes --format copilot → top-level additionalContext, the channel first (the matching note reached the model on Copilot CLI 1.0.128, 2026-12-16; in app 1.8.0 a nonce on this event reached the model, cerne's command not run there)",
		Droid:      "UserPromptSubmit hook (prompt-notes) → additionalContext",
	},
	{
		// F-0457: the documented context channel decides before vs after the tool.
		Capability: "Notes by declared trigger (F-0457)",
		Claude:     "before the tool: PreToolUse/Bash (cerne-tool-notes.sh); edits through the work gate",
		Cursor:     "preToolUse Shell → cerne hook tool-notes; postToolUse Shell|Write → cerne hook tool-notes --after --format cursor in .cursor/hooks.json",
		Codex:      "before the tool: PreToolUse, matcher Bash; edits through the work gate",
		Gemini:     "after the tool: AfterTool, matcher run_shell_command|write_file|replace → additionalContext (documented envelope, not validated live)",
		Copilot:    "after the tool: postToolUse, matchers bash and create|edit|apply_patch → top-level additionalContext",
		Droid:      "after the tool: PostToolUse, matcher Execute|Edit|Create|ApplyPatch → additionalContext (a PreToolUse context never reaches Droid's model)",
	},
	{
		// F-0699: the board row and the F-0457 trigger row, for a caveat.
		Capability: "Caveats (CV-)",
		Claude:     "at session start, first on the board, and in each subagent (SubagentStart); before the tool on a matching bash:/edit: trigger, ahead of the notes (cerne-tool-notes.sh, the work gate)",
		Cursor:     "at session start (sessionStart → additional_context); after the tool on a matching trigger (postToolUse Shell|Write → tool-notes --after); no subagent block (subagentStart has no additional_context)",
		Codex:      "at session start (SessionStart → additionalContext); before the tool on a matching trigger (PreToolUse Bash, the work gate on Edit|Write); and in each subagent (SubagentStart)",
		Gemini:     "at session start (SessionStart → additionalContext); after the tool on a matching trigger (AfterTool, documented envelope, not validated live)",
		Copilot:    "at session start (sessionStart) and in each subagent (subagentStart) → top-level additionalContext; after the tool on a matching trigger (postToolUse)",
		Droid:      "at session start (SessionStart → additionalContext); after the tool on a matching trigger (PostToolUse); no subagent block (no SubagentStart hook)",
	},
	{
		// B-0054: every contact point the harness documents context on, past
		// session start (the board row), so a session that only talks or only
		// runs shell commands still hears the project channel.
		Capability: "Project channel mid-session (F-0325, B-0054)",
		Claude:     "UserPromptSubmit (cerne-prompt-notes.sh), PreToolUse/Bash (cerne-tool-notes.sh) and the work gate on Edit|Write → additionalContext; Stop reminder for what is addressed and unanswered",
		Cursor:     "preToolUse Shell → cerne hook tool-notes; postToolUse Shell|Write → cerne hook tool-notes --after --format cursor in .cursor/hooks.json",
		Codex:      "UserPromptSubmit (prompt-notes) and, before the tool, PreToolUse, matchers Bash (tool-notes) and Edit|Write (work gate) → additionalContext",
		Gemini:     "after the tool: AfterTool, matcher run_shell_command|write_file|replace → additionalContext (documented envelope, not validated live)",
		Copilot:    "after the tool: postToolUse, matchers bash and create|edit|apply_patch → top-level additionalContext",
		Droid:      "UserPromptSubmit (prompt-notes) and, after the tool, PostToolUse, matcher Execute|Edit|Create|ApplyPatch (tool-notes) → additionalContext",
	},
	{
		// F-0491: a session waiting for its user passes no contact point.
		Capability: "Wake an idle session (F-0491)",
		Claude:     "after a post, one line to the idle session's inbox socket (cross-session messaging, Claude Code 2.1.224 or later) when its last mode is default, acceptEdits, auto or dontAsk; a session in bypassPermissions or an unknown mode holds such a message, so it is not written to and gets it at its next contact point; not on Windows, whose inbox needs the session's token",
		Cursor:     degraded + ": no documented way to open a turn in an idle session — the message waits for the next contact point",
		Codex:      degraded + ": only the app-server connection's owner starts a turn, and cerne does not own the TUI's — the message waits for the next contact point",
		Gemini:     degraded + ": no documented way to open a turn in an idle session — the message waits for the next contact point",
		Copilot:    "after a post, one line to the socket of cerne's extension (.github/extensions/cerne/extension.mjs, written by the install), which opens the turn with session.send (enqueue): Copilot CLI (with experimental features on) and app, in a trusted folder and after \"Yes, and always allow\" on its launch prompt; a session in allow-all (in the app, from its first message), or whose mode the extension cannot read, gets it at its next contact point (verified end to end on Copilot CLI 1.0.128; on app 1.8.0 only the mechanism was probed, cerne's extension not run); not on Windows",
		Droid:      degraded + ": no documented way to open a turn in an idle session — the message waits for the next contact point",
	},
	{
		Capability: "CERNE_ACTOR=agent (human gates)",
		Claude:     "settings.json env block + CLAUDECODE=1 on every shell Claude Code runs (B-0030) — no install",
		Cursor:     "CURSOR_AGENT=1 on Cursor's agent shells (seen in 3.25.6, undocumented) — no install",
		Codex:      "shell_environment_policy.set in .codex/config.toml, or CODEX_THREAD_ID (non-empty) on Codex's tool shells — no install (B-0051)",
		Gemini:     ".gemini/.env",
		Copilot:    "env block on each hook + COPILOT_CLI=1 on the bash tool shell — measured on Copilot CLI 1.0.128 (2026-12-16), VS Code 1.151.0 (2026-12-18), app 1.8.0 (2026-12-16) and the cloud agent (2026-12-18) — no install",
		Droid:      "SessionStart hook writes export CERNE_ACTOR=agent to CLAUDE_ENV_FILE (session-context --format droid), which Droid sources before each Execute",
	},
	{
		Capability: "Document author (CERNE_PROVIDER, F-0375)",
		Claude:     "no declaration — the model is read from the session transcript",
		Cursor:     "no declaration — the hooks record each session's model from the hook payload (model_id, else model), and a write from Cursor's agent shell is provider cursor with that model; CURSOR_CONVERSATION_ID in the agent shell attributes the write to that conversation when its cursor-sessions record is fresh (F-0525); no model when the Cursor sessions in play disagree (F-0513)",
		Codex:      "CERNE_PROVIDER=openai in shell_environment_policy.set; no model exposed",
		Gemini:     "CERNE_PROVIDER=google in .gemini/.env; no model exposed",
		Copilot:    "COPILOT_AGENT_SESSION_ID on the agent shell names the session (a subagent's resolves to its parent's); the model is read from the session's events.jsonl (the pending tool call's model) — no declaration (probed live on Copilot CLI 1.0.128, 2026-12-16)",
		Droid:      degraded + ": Droid exposes neither the model nor its vendor (Factory Router, own keys) — no declaration",
	},
	{
		Capability: "Subagents with live board",
		Claude:     "SubagentStart hook (cerne-subagent-context.sh)",
		Cursor:     degraded + ": subagentStart has no additional_context",
		Codex:      "SubagentStart → cerne hook subagent-context --format codex → additionalContext: the rules, the parent session's bound work or card with cerne context <id>, caveats and pending channel messages; other sessions' work left out (probed on codex-cli 0.169.0 exec and app-server, spawn_agent; the TUI is not driven; in a manual run the approvals reviewer started no SubagentStart hook)",
		Gemini:     degraded + ": subagents are a preview feature",
		Copilot:    "subagentStart → cerne hook subagent-context --format copilot → top-level additionalContext with the rules and the active work (probed live on Copilot CLI 1.0.128, 2026-12-16; in app 1.8.0 a nonce on this event reached the subagent, cerne's command not run there)",
		Droid:      degraded + ": no SubagentStart hook",
	},
	{
		Capability: "Authoring guide",
		Claude:     "delivered to .claude/skills/cerne-authoring/ — " + GuideCondition(ProviderClaude),
		Cursor:     "delivered to .cursor/skills/ (cerne-authoring + cerne-self-learning; cerne skill install --provider cursor writes nothing under .claude/) — " + GuideCondition(ProviderCursor),
		Codex:      "delivered to .agents/skills/cerne-authoring/ + a short pointer block in AGENTS.md — " + GuideCondition(ProviderCodex),
		Gemini:     "delivered to .gemini/skills/cerne-authoring/ + a short pointer block in GEMINI.md — " + GuideCondition(ProviderGemini),
		Copilot:    "delivered, the whole skill set, to one folder only (.claude/skills/cerne-authoring/ when Claude Code is connected, .github/skills/cerne-authoring/ when it is not, never both) + .github/instructions/cerne.instructions.md pointing at it — " + GuideCondition(ProviderCopilot),
		Droid:      "delivered to .agents/skills/cerne-authoring/ + a short pointer block in AGENTS.md, the copy Codex reads too — " + GuideCondition(ProviderDroid),
	},
	{
		Capability: "Double execution with the .claude hooks",
		Claude:     NotApplicable,
		Cursor:     "dedup in cerne hook * per Cursor call when .cursor/hooks.json and Third-Party Imports both fire",
		Codex:      NotApplicable,
		Gemini:     NotApplicable,
		Copilot:    "Copilot also runs the cerne hooks of .claude/settings.json: the first --format copilot call of a session marks its Copilot layer live and the .claude calls then exit before any effect, one binding per work start (probed live on Copilot CLI 1.0.128, 2026-12-16); a surface that never loads .github/hooks keeps the .claude binding and marks nothing delivered",
		Droid:      "none documented: Droid reads its hooks from .factory/ (R-0184)",
	},
	{
		Capability: "Trust prerequisite",
		Claude:     "none",
		Cursor:     "trusted workspaces",
		Codex:      "projects.<path>.trust_level + per-hook trust review",
		Gemini:     "trusted folders",
		Copilot:    "trusted folder: in prompt mode an untrusted folder skips the repository hooks (probed); the cloud agent needs none; cerne reads only its trustedFolders list (read-only) and warns at install, in cerne harness and on the agent shell",
		Droid:      "trusted folder in the TUI; droid exec runs the hooks without asking",
	},
	{
		Capability: "Agent sandbox: cache and local backend writable (F-0474, F-0512)",
		Claude:     NotApplicable,
		Cursor:     ".cursor/sandbox.json additionalReadwritePaths with ~/ paths, merged key by key, written only by an explicit hook install (never by a renewal); the cache needs a project_id that is one folder name, a local backend must be a git repository that is neither the home nor holds it; a machine-specific folder (CERNE_CACHE_DIR, XDG_CACHE_HOME, a backend outside the home) or invalid JSON writes nothing and prints the block for ~/.cursor/sandbox.json",
		Codex:      ".codex/config.toml profile cerne extending :workspace, with ~/ paths, written only by an explicit hook install (never by a renewal); a machine-specific folder prints the snippet for ~/.codex/config.toml",
		Gemini:     NotApplicable,
		Copilot:    NotApplicable,
		Droid:      NotApplicable,
	},
	{
		Capability: "Network for pull and push (--network, F-0484, F-0512)",
		Claude:     NotApplicable,
		Cursor:     "--network adds only the remote backend's host to networkPolicy.allow in .cursor/sandbox.json: no default, and nothing is written when a deny entry could match the host (exact, *, *.domain, an IP or CIDR); a local backend opens nothing",
		Codex:      "--network sets enabled = true under [permissions.cerne.network]: the whole network, Codex has no domain list",
		Gemini:     NotApplicable,
		Copilot:    NotApplicable,
		Droid:      NotApplicable,
	},
	{
		Capability: "MCP server (cerne mcp)",
		Claude:     NotApplicable,
		Cursor:     ".cursor/mcp.json mcpServers.cerne (stdio, cerne mcp), written only by an explicit hook install; Cursor does not read the root .mcp.json",
		Codex:      "not delivered: cerne writes no MCP server entry for Codex; add it by hand with codex mcp add cerne -- cerne mcp --dir /path/to/your/project",
		Gemini:     "not delivered: cerne writes no MCP server entry for Gemini; add it by hand, from the project folder, with gemini mcp add cerne cerne mcp",
		Copilot:    "root .mcp.json mcpServers.cerne with the explicit tools list; the cloud agent gets the block with its env from cerne hook install --cloud, pasted in the repository settings",
		Droid:      ".factory/mcp.json mcpServers.cerne (cerne mcp, run directly)",
	},
	{
		Capability: "Plugin",
		Claude:     ".claude-plugin/ (claude plugin install cerne@cerne)",
		Cursor:     noPlugin,
		Codex:      noPlugin,
		Gemini:     noPlugin,
		Copilot:    "root plugin.json, Agent Plugins 1.0 (copilot plugin marketplace add henriquesakata/cerne + copilot plugin install cerne@cerne) — verified on Copilot CLI 1.0.128 (2026-12-16); not run on VS Code 1.151.0 or app 1.8.0",
		Droid:      noPlugin,
	},
	{
		Capability: "Cloud agent environment",
		Claude:     NotApplicable,
		Cursor:     NotApplicable,
		Codex:      NotApplicable,
		Gemini:     NotApplicable,
		Copilot:    ".github/workflows/copilot-setup-steps.yml from cerne hook install --cloud (Actions sessions only; the cloud sandbox runs no setup steps)",
		Droid:      NotApplicable,
	},
}

// ParityMatrix renders the provider parity matrix as the markdown document
// committed at docs/provider-parity.md.
func ParityMatrix() string {
	var b strings.Builder
	b.WriteString(`# Provider parity matrix

<!-- GENERATED from internal/hooks/parity.go (F-0174) — do not edit by hand.
     A golden test pins this file to the table the installer actually uses. -->

[Documentation map](../README.md#where-to-start)

What ` + "`cerne hook install`" + ` (and, for the authoring guide, ` + "`cerne skill install`" + `) delivers per provider. Capabilities marked
**degraded** are limitations of the provider's extension surface (or await
live validation) and are reported as ` + "`skipped`" + ` lines, with the manual
step, in the install output. Research provenance: R-0035 (Codex), R-0036
(Gemini), R-0037 (Cursor), R-0146 and R-0147 (Cursor sandbox and MCP), R-0101 (Copilot hooks), R-0184 and R-0186 (Droid hooks and MCP); the authoring-guide paths: R-0064 (Codex), R-0065 (Gemini), R-0066 (Cursor), R-0185 (Droid), in the cerne backend. The ids on this page (the F-, B- and R- numbers) are records in cerne's own documentation backend, which is not public; they let the maintainers trace each cell to the delivery or the research behind it.

| Capability | Claude Code | Cursor | Codex CLI | Gemini CLI | GitHub Copilot | Droid (Factory) |
|---|---|---|---|---|---|---|
`)
	for _, r := range parityTable {
		b.WriteString("| " + r.Capability + " | " + r.Claude + " | " + r.Cursor + " | " + r.Codex + " | " + r.Gemini + " | " + r.Copilot + " | " + r.Droid + " |\n")
	}
	b.WriteString(`
` + copilotBySurface() + codexBySurface() + `
"Delivered" means the file is in place; cerne cannot verify that the agent loads it,
so the row states the load condition from the agent's own docs. An agent whose config
folder is absent gets a ` + "`not detected`" + ` line from ` + "`cerne skill install`" + `, with the
step to run first.

Install: ` + "`cerne hook install`" + ` (claude + auto-detected providers by
config dir) or ` + "`cerne hook install --provider cursor,codex,gemini,copilot,droid`" + `.

How to connect an agent: [Connect your agents](how-to/connect-agents.md). What each agent receives, in short, and how it has been tested: [Agent integrations](reference/agent-integrations.md).
`)
	return b.String()
}

// copilotBySurface renders the measured Copilot state per surface (F-0631): one
// row per Copilot capability, one column per surface, each headed by the
// surface version and the date of its latest full run. The runtime suffix after "+"
// stays in copilot_probes.json.
func copilotBySurface() string {
	ps, err := CopilotProbes()
	if err != nil {
		return ""
	}
	return renderBySurface(ProviderCopilot, "Copilot", copilotIntro, ps)
}

const copilotIntro = "The state measured by the live probe (`scripts/copilot-probe.sh`), from the latest full run of each surface (a cell proven in another run carries that run's version and date): verified, degraded, failed, or not_run (not exercised there). vscode is VS Code's default chat, which runs the Copilot harness; its Local harness (`chat.defaultToCopilotHarness` off) is not covered."

const codexIntro = "The state measured by the no-model probe (`go run ./internal/hooks/cmd/copilotprobe codex`, plan: scripted (no model)): Codex ran against a scripted local endpoint, so no Codex model was called, and the session rollout shows what reached it. exec is `codex exec`; app-server is the connection the IDE extension and the desktop app use; the TUI is not driven, so every cli cell is not_run with the way to redo it by hand. A not_run cell was out of the probe's reach: it is not a pass and not a failure. The columns carry the version and date of each run; the proofs are in `internal/cli/testdata/codex/`."

// codexBySurface renders the measured Codex state per surface (F-0659); empty
// until a run is recorded in codex_probes.json.
func codexBySurface() string {
	ps, err := CodexProbes()
	if err != nil || len(ps) == 0 {
		return ""
	}
	return "\n" + renderBySurface(ProviderCodex, "Codex", codexIntro, ps)
}

func renderBySurface(prov Provider, title, intro string, ps []ProbeRun) string {
	latest := LatestBySurface(ps)
	current := currentCells(ps)
	var surfaces []string
	head, sep := "| Capability |", "|---|"
	for _, s := range probeSurfaces[prov] {
		if p, ok := latest[s]; ok {
			v, _, _ := strings.Cut(p.SurfaceVersion, "+")
			surfaces = append(surfaces, s)
			head += " " + s + " " + v + " (" + p.Date + ") |"
			sep += "---|"
		}
	}
	var b strings.Builder
	b.WriteString("## " + title + " by surface\n\n" + intro + "\n\n" + head + "\n" + sep + "\n")
	for _, c := range capabilities(parityTable, prov) {
		b.WriteString("| " + c + " |")
		for _, s := range surfaces {
			st := current[s][c].Cell.State
			if st == "" {
				st = "not_run" // no run carries this capability
			}
			b.WriteString(" " + st + cellRun(latest[s], current[s][c]) + " |")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// cellRun is the " (version, date)" a cell shows when it was proven in a run
// other than the surface's own; "" otherwise.
func cellRun(run ProbeRun, c CellAt) string {
	if v, _, _ := strings.Cut(run.SurfaceVersion, "+"); c.Version == "" || (c.Version == v && c.Date == run.Date) {
		return ""
	}
	return " (" + c.Version + ", " + c.Date + ")"
}
