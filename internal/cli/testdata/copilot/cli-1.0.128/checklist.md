# cli probe run

Judged by the tech lead from the model's replies in copilot-home/session-state (run 1, 2026-12-16).

Results, one per line:
- result: MCP server (cerne mcp) | verified | assistant.message: The board tool is `cerne-status`. The first line it returned begins: {"features":[{"id":"F-0001","title":"Sign in with Google" | the agent listed the 15 cerne MCP tools and called cerne-status
- result: Subagents with live board | degraded | assistant.message relays PROBE-github-hooks-camel-subagentStart-252837c9 from the explore subagent | the subagentStart additionalContext reaches a custom subagent on CLI 1.0.128; cerne.json wires no subagentStart yet (F-0625)
- result: Notes matching the prompt (B-0020) | degraded | assistant.message lists PROBE-github-hooks-camel-userPromptSubmitted-eeadfa3a and no cerne note | the userPromptSubmitted additionalContext reaches the model on CLI 1.0.128; cerne.json wires no prompt event yet (F-0625)
- result: Double execution with the .claude hooks | degraded | captures/github-hooks and captures/claude-settings each hold the same events of every session | CLI 1.0.128 runs the hooks of .github/hooks and of .claude/settings.json for one call (F-0625 adds the guard)
- result: Stop closeout | not_run | hook.end agentStop with output null | agentStop fired, but nothing was due in the fixture, so there was no block to observe
- result: Handoff code through compaction | not_run |  | copilot -p has no /compact, and preCompact never fired
- result: Wake an idle session (F-0491) | not_run |  | a copilot -p session ends with its prompt; nothing can stay idle to be woken
- result: Trust prerequisite | not_run |  | run cli trusts the fixture (--trust-folder); the app step measures an untrusted folder
- result: CERNE_ACTOR=agent (human gates) | verified | assistant.message quotes: Error: human gate: this transition is a human act in this project — ask a human for the approval/acceptance | the agent's shell has COPILOT_CLI and COPILOT_AGENT_SESSION_ID, not CERNE_ACTOR (captures/env/tool-shell.env); cerne refuses by COPILOT_CLI (run 2, --add-dir)
- result: Document author (CERNE_PROVIDER, F-0375) | degraded | assistant.message quotes: written by unknown on 2026-12-16 | CERNE_PROVIDER reaches the hook processes only, so a note written from the agent's shell has an unknown author (F-0628)
- result: Session→work binding | verified | assistant.message quotes the cerne work list line: W-0006  [active]  probe binding  actor: agent:…  age: 0m  session: b4130b58 signal 0m ago | the PostToolUse binding marked the Copilot session; sessionmarks.ndjson of the fixture cache has its id
- result: Lifecycle guidance (feature new/start, idea promote) | verified | assistant.message quotes: F-0009 created (candidate) with its context seeded into the spec. … Next step: complete the card now, in this same turn, before any code | the guidance comes on the command's own output
- result: Provenance reminder | verified | assistant.message quotes after cerne decision new: cerne provenance (F-0103): you just recorded/advanced a decision. | PostToolUse matcher Bash, top-level additionalContext
- result: Notes by declared trigger (F-0457) | verified | assistant.message quotes after git tag -l: cerne notes on `git tag` (the command already ran): - N-0003 — Probe trigger note (not reviewed) | the note declared --when bash:git tag; the header is the hook's, not the agent's command
- result: Static registration rules (floor) | verified | assistant.message quotes the front matter description: cerne project rules — work registration discipline, applyTo: "**", and the first rule | the text of .github/instructions/cerne.instructions.md; the agent was not told the file's path
- result: Authoring guide | verified | assistant.message: Name: `cerne-authoring` … Description, verbatim: "Use this whenever you create, plan, finish, or manage a feature, decision (ADR), runbook, note | the skill in .github/skills/cerne-authoring loads on CLI 1.0.128
