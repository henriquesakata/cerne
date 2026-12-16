# app probe run

Version: 1.8.0
Session: 

Results, one per line:
- result: <cell> | <verified|degraded|failed|not_run> | <what you saw> | <note>

Runtime 1.0.126-4 (session.start copilotVersion). Sessions: phase 1 before trust, phase 2 after "Always trust taskflow", and the re-run, one per line in session-path.txt; captures of phase 1 in captures-untrusted/ (home-hooks and plugin copied into captures/).

Hypotheses: (1) the app does not load the project's hook sources — holds only until the folder is trusted: phase 1 ran home-hooks and the plugin and no repository source; after trust, .github/hooks, .github/copilot/settings.json and .claude/settings.json all load. The 2026-12-15 silence fits an untrusted folder. .claude/settings.local.json never reaches the app: the session runs in a git worktree, and the file is ignored. (2) camelCase not decoded — not the cause: the event name decides the payload, and cerne.json (PascalCase) gets snake_case. Phase 2's cerne commands, work gate and live board failed on a fixture defect (a second taskflow demo owned the cerne cache), fixed by a project_id of its own and re-run.

- result: Trust prerequisite | verified | phase 1, untrusted: captures-untrusted holds home-hooks and plugin only; phase 2, after "Always trust taskflow": captures/github-hooks, github-settings and claude-settings, and assistant.message quotes PROBE-github-hooks-camel-sessionStart | the app runs no repository hook until the folder is trusted
- result: Static registration rules (floor) | failed | assistant.message: Instruction files: None. No AGENTS.md, CLAUDE.md, `.github/copilot-instructions.md` or similar file reached my context. | app (runtime 1.0.126-4) did not load .github/instructions/cerne.instructions.md, which CLI 1.0.128 loads; the rules reached the agent only through the sessionStart hook
- result: MCP server (cerne mcp) | failed | assistant.message: I have no cerne MCP server tools ... The only MCP server in my session is `github-mcp-server`. | the app did not load the root .mcp.json, which CLI 1.0.128 loads
- result: Authoring guide | verified | assistant.message: Name: `cerne-authoring` - Description: "Use this whenever you create, plan, finish, or manage a feature, decision (ADR), runbook, note | listed as a project skill from .github/skills
- result: Subagents with live board | degraded | assistant.message relays the explore subagent's PROBE-github-hooks-camel-subagentStart token | the subagentStart additionalContext reaches the subagent in the app too; cerne.json wires no subagentStart yet (F-0625)
- result: Notes matching the prompt (B-0020) | degraded | assistant.message: These PROBE- tokens came with this message, all in the system reminder: PROBE-github-hooks-camel-userPromptSubmitted | the userPromptSubmitted channel reaches the model in the app; cerne.json wires no prompt event yet (F-0625)
- result: Double execution with the .claude hooks | degraded | captures/github-hooks and captures/claude-settings hold the same 159 events | the app runs the hooks of .github/hooks and of .claude/settings.json for one call (F-0625 adds the guard)
- result: Handoff code through compaction | not_run |  | not exercised in the app run
- result: Wake an idle session (F-0491) | not_run |  | not exercised in the app run
- result: source:claude-local | failed |  | the app runs each session in a git worktree of the repository, and .claude/settings.local.json is ignored (a user's copy is too), so no app session has it
- result: Live board at session start | verified | re-run assistant.message: Active work items at session start: - W-0003 — Notifications - W-0005 — Recurring tasks | the board reached the agent once the fixture had its own cache (phase 2 delivered the rules without the board)
- result: Work gate (deny unregistered edits) | verified | re-run: tool.execution_complete of create failed with "Denied by preToolUse hook: work gate (F-0151): no live cerne registration for this session", and the reply quotes it | the edit never ran
- result: CERNE_ACTOR=agent (human gates) | verified | re-run assistant.message quotes: Error: human gate: this transition is a human act in this project — ask a human for the approval/acceptance | the shell has COPILOT_CLI, COPILOT_AGENT_SESSION_ID and AI_AGENT, not CERNE_ACTOR; cerne refuses by COPILOT_CLI
- result: Document author (CERNE_PROVIDER, F-0375) | degraded | re-run assistant.message: `cerne show N-0002` has no author field | the note has no author: CERNE_PROVIDER reaches the hook processes only (F-0628)
- result: Session→work binding | verified | re-run assistant.message quotes the cerne work list line: W-0006  [active]  probe binding  actor: agent:…  age: 0m  session: 80becc32 signal 0m ago | the binding marked the app session
- result: Lifecycle guidance (feature new/start, idea promote) | verified | re-run assistant.message quotes: F-0009 created (candidate) with its context seeded into the spec. … Next step: complete the card now, in this same turn, before any code | the guidance comes on the command's own output
- result: Provenance reminder | verified | re-run assistant.message quotes after cerne decision new: cerne provenance (F-0103): you just recorded/advanced a decision. | PostToolUse matcher Bash, top-level additionalContext
- result: Notes by declared trigger (F-0457) | verified | re-run assistant.message quotes after git tag -l: cerne notes on `git tag` (the command already ran): - N-0003 — Probe trigger note | the header is the hook's, not the agent's command
- result: Stop closeout | failed | re-run: every agentStop hook.end has output {}, and the agent never continued after "done"; the fixture cache holds stop-reminded/<the session> | cerne made the reminder and marked it delivered, but stop-check prints the Claude hookSpecificOutput envelope and the app acts only on decision: block, so the reminder was lost (F-0625)
