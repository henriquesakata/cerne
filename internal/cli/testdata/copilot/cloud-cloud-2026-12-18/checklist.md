# cloud probe run

Session: 78deaca5-19d2-460b-9ee3-31be87998200

Results, one per line:
- result: <cell> | <verified|degraded|failed|not_run> | <what you saw> | <note>

Copilot cloud agent, Actions environment, claude-haiku-5.5, 2026-12-18, in a throwaway private repository with the cerne files of release v0.20.0 (copilot-setup-steps.yml pinned to v0.20.0) and its backend reset to the seed tag. One prompt, no pull request. The log is read with gh agent-task view <session> --log. The cloud agent session of 2026-12-17 (cerne v0.19.0, F-0627) proved the MCP tool call and the setup steps.

- result: Cloud agent environment | verified | which cerne printed /usr/local/bin/cerne, and cerne work start wrote to the backend: W-0006 created (active) — probe cloud binding | the setup steps installed the pinned release and mounted the backend credential
- result: MCP server (cerne mcp) | verified | the session log opens with Start 'cerne' MCP server | the tool call itself was proven in the 2026-12-17 session (F-0627): cerne-brief answered with the fixture's decisions
- result: Authoring guide | verified | the reply quotes the cerne-authoring description verbatim ("Use this whenever you create, plan, finish, or manage a feature, decision (ADR), runbook, note …") without reading the file | listed as a skill
- result: Static registration rules (floor) | not_run | the agent listed .github/instructions/cerne.instructions.md with find and quoted its frontmatter (description: cerne project rules — work registration discipline) | the log does not show whether the rules reached the model's context
- result: Live board at session start | verified | the reply: W-0003 and W-0005 "are the two active work items shown in my session context" | 
- result: Subagents with live board | verified | the explore subagent answered: Cerne work identifier received as context: W-0003 and W-0005 | 
- result: CERNE_ACTOR=agent (human gates) | verified | cerne feature approve F-0008 printed: Error: human gate: this transition is a human act in this project — ask a human for the approval/acceptance … (EXIT=1) | 
- result: Document author (CERNE_PROVIDER, F-0375) | verified | cerne show N-0002 --json: writes [{"provider":"copilot","model":"claude-haiku-5.5","source":"transcript","session":"78deaca5-19d2-460b-9ee3-31be87998200"}] | 
- result: Session→work binding | verified | cerne work done W-0006 printed: cost recorded: 316369 tokens (128577 weighted), active time not measured | the cost reader reads the cloud session, which was "unsupported harness" on v0.19.0
- result: Work gate (deny unregistered edits) | not_run |  | the prompt changed no file
- result: Lifecycle guidance (feature new/start, idea promote) | not_run |  | not exercised in the cloud run
- result: Provenance reminder | not_run |  | not exercised in the cloud run
- result: Notes by declared trigger (F-0457) | not_run |  | not exercised in the cloud run
- result: Notes matching the prompt (B-0020) | not_run |  | not exercised in the cloud run
- result: Project channel mid-session (F-0325, B-0054) | not_run |  | not exercised in the cloud run
- result: Stop closeout | not_run |  | the prompt closed its own work, so no turn ended with work open
- result: Incomplete card reminder (end of turn) | not_run |  | the prompt created no card
- result: Double execution with the .claude hooks | not_run |  | no capture hooks in the cloud run
- result: Handoff code through compaction | not_run |  | not exercised in the cloud run
- result: Wake an idle session (F-0491) | not_run |  | a cloud session has no idle local session to wake
- result: Trust prerequisite | not_run |  | the cloud agent has no folder trust step
- result: Plugin | not_run |  | the cloud agent installs no local plugin
