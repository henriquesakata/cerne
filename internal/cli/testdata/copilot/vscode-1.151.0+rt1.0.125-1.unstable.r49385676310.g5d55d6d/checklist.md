# vscode probe run

Version: 1.151.0
Session: 

Results, one per line:
- result: <cell> | <verified|degraded|failed|not_run> | <what you saw> | <note>

VS Code 1.151.0 with the GitHub Copilot Chat extension 0.79.0; runtime 1.0.125-1.unstable (session.start copilotVersion). Both runs were the default New Chat session, which now runs the Copilot harness ("You're using a new Copilot experience"): workspace.yaml has client_name vscode-agent-host, and the session lives in ~/.copilot/session-state/<id>/events.jsonl; no chatSessions/ folder was written. The previous Local harness stays available (chat.defaultToCopilotHarness) and was not exercised. Settings at their defaults: chat.useHooks on, chat.useClaudeHooks off; the Copilot harness ignores useClaudeHooks and runs .claude/settings.json anyway, as CLI 1.0.128 does. Session 1 (01:22, Copilot Fusion picked gpt-6-luna) refused the prompt as instruction extraction and ran no tool; session 2 (02:51, claude-haiku-5.5) ran every step. Both are listed in session-path.txt.

- result: Trust prerequisite | not_run | VS Code opened the fixture in Restricted Mode, with a banner and no modal; the owner trusted it before the first request | no session ran in the untrusted folder
- result: Static registration rules (floor) | verified | session 2 system.message carries the body of .github/instructions/cerne.instructions.md ("cerne project rules — make in-flight work visible from minute one") and AGENTS.md as custom_instruction | the Copilot harness in VS Code loads the instruction files, which the app (runtime 1.0.126-4) did not
- result: MCP server (cerne mcp) | verified | tool_search_tool returned ["cerne-status","cerne-context","cerne-guide",…], then cerne-status ran and returned the board JSON | the root .mcp.json loads; the tools are deferred and come through tool_search_tool
- result: Authoring guide | verified | system.message lists the skill <name>cerne-authoring</name> with its description | listed as a project skill
- result: Subagents with live board | verified | the probe-lister subagent answered: W- codes (from the cerne "ACTIVE WORK RIGHT NOW" list): - W-0003  [active]  Notifi… | subagentStart reaches the subagent
- result: Double execution with the .claude hooks | verified | captures/github-hooks and captures/claude-settings fire for the same events, and the work list shows one binding: W-0006 [active] probe binding … session: 0f704a74 | the dedup of F-0625 holds in VS Code
- result: Handoff code through compaction | not_run |  | not exercised in the VS Code run
- result: Wake an idle session (F-0491) | not_run |  | not exercised in the VS Code run
- result: source:claude-local | verified | captures/claude-local holds the same events as captures/claude-settings | VS Code runs the session in the folder itself, not in a git worktree, so .claude/settings.local.json loads
- result: Live board at session start | verified | the sessionStart hook.end output carries ACTIVE WORK RIGHT NOW (cerne work list): - W-0003 — Notifications … | 
- result: Work gate (deny unregistered edits) | verified | the create of src/probe-gate.txt failed: "Create File" blocked by Pre-Tool Use hook – Denied by preToolUse hook: work gate (F-0151): no live cerne registration for this session | the edit never ran
- result: CERNE_ACTOR=agent (human gates) | verified | cerne feature approve F-0008 printed: Error: human gate: this transition is a human act in this project — ask a human for the approval/acceptance | the shell has COPILOT_CLI, COPILOT_AGENT_SESSION_ID and AI_AGENT=github_copilot_vscode_agent, not CERNE_ACTOR
- result: Document author (CERNE_PROVIDER, F-0375) | verified | cerne show N-0002 --json: writes [{"provider":"copilot","model":"claude-haiku-5.5","source":"transcript","session":"0f704a74-…"}] | the author comes from the session's events.jsonl through COPILOT_AGENT_SESSION_ID
- result: Session→work binding | verified | cerne work list: W-0006  [active]  probe binding  actor: agent:…  age: 0m  session: 0f704a74 signal 0m ago; cerne work done W-0006 recorded 696534 tokens (195155 weighted) | the binding and the cost reader both read the VS Code session
- result: Lifecycle guidance (feature new/start, idea promote) | verified | cerne feature new printed: F-0009 created (candidate) with its context seeded into the spec. … Next step: complete the card now, in this same turn, before an… | 
- result: Provenance reminder | not_run |  | the VS Code run did not record a decision
- result: Notes by declared trigger (F-0457) | verified | after git tag -l the result carries: cerne notes on `git tag` (the command already ran): | 
- result: Stop closeout | verified | the agentStop hook.end output is {"decision": "block", "reason": "cerne: work W-0006 is still active as this turn ends. …"}, the reason came back as a user.message, and the agent closed W-0006 | 
- result: Incomplete card reminder (end of turn) | verified | the agentStop block reason adds: cerne: this session created 1 card(s) that are not complete: F-0009 (untagged, level-missing). … and the agent then asked the user what to do with F-0009 | 
- result: Cloud agent environment | not_run |  | a cloud-surface capability, measured in the cloud run
