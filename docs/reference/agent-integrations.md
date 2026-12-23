# Agent integrations

[Documentation map](../../README.md#where-to-start)

cerne is built for six agents: Claude Code, Cursor, Codex CLI, Gemini CLI, GitHub Copilot and Droid (Factory). It has been used extensively only with Claude Code. Support for Cursor, Codex CLI and GitHub Copilot grew in November 2026, and Droid's in December 2026; each passed its delivery's tests, but has seen little real use yet. For GitHub Copilot the state measured on each surface, with version and date, is in the row below and in [Provider parity matrix](../provider-parity.md). "Supported" below means cerne installs the files; it does not mean the integration has been validated in daily use.

| Agent | What `init` / `cerne hook install` delivers | How it has been tested |
|---|---|---|
| **Claude Code** | Both skills in `.claude/skills/`, the hook scripts in `.claude/hooks/`, and the hooks and `CERNE_ACTOR=agent` in `.claude/settings.json` | **Extensively.** cerne is developed with it every day |
| **Cursor** | A rule in `.cursor/rules/cerne.mdc`, hooks, the authoring guide in `.cursor/skills/` | **Partially.** Light use; some hooks are degraded or not wired yet |
| **Codex CLI** | Hooks and `.codex/config.toml`, the guide in `.agents/skills/` plus a pointer in `AGENTS.md` | **Measured without a model.** Codex 0.169.0 (`exec` and the app-server, 2026-12-21; the three reminders 2026-12-22) ran against a scripted local endpoint: the `AGENTS.md` line, the `cerne-authoring` skill, the session board, matching notes, the work gate, `CERNE_ACTOR`/`CERNE_PROVIDER`, the sandbox profile, the end-of-turn closeout and the work, research and findings reminders, the resume after a compaction (work or card, its task and out-of-scope items, the last handoff) and the context of a subagent (the rules, the parent session's work or card, `cerne context <id>`) reached the session. The TUI is not driven, and what the scripted turn cannot reach is `not_run` in the [Codex by surface table](../provider-parity.md). Evidence in `internal/cli/testdata/codex/`; re-run with `go run ./internal/hooks/cmd/copilotprobe codex` (see `cerne guide "how do I check which Codex surfaces cerne was measured on"`) |
| **Gemini CLI** | `.gemini/settings.json` and `.gemini/.env`, the guide in `.gemini/skills/` plus a pointer in `GEMINI.md` | **Not tested.** Built from Gemini's documentation |
| **GitHub Copilot** | An instructions file in `.github/instructions/cerne.instructions.md`, hooks in `.github/hooks/cerne.json`, the guide in `.claude/skills/` when Claude Code is connected, else `.github/skills/` | **Measured on each surface** (live probe): CLI 1.0.128 and VS Code 1.151.0 (default chat) mostly verified; app 1.8.0 has failed and degraded rows; cloud agent 2026-12-18 verified for what its sessions run. Little real-project use |
| **Droid (Factory)** | Hooks in `.factory/settings.json`, the MCP server in `.factory/mcp.json`, the guide in `.agents/skills/` plus a pointer in `AGENTS.md` | **Not tested.** Built from Factory's documentation; the session with a real Droid is still pending |
| **Any MCP client** | `cerne mcp` over stdio: reads, and records notes, references, runbooks and research ([MCP tools](mcp-tools.md); `--read-only` to only read) | Covered by automated tests through the MCP Go SDK client; not validated against specific clients |

"Delivered" means the file is in place: cerne cannot verify that an agent loads it. What each agent receives, its load condition and what degrades are in the [provider parity matrix](../provider-parity.md), generated from the installer's own table.

| Agent | Hooks | Authoring guide (`cerne-authoring`) | Load condition (agent's docs) |
|---|---|---|---|
| Claude Code | `.claude/hooks/`, `.claude/settings.json` | `.claude/skills/` | loaded automatically |
| Cursor | `.cursor/rules/cerne.mdc`, `.cursor/hooks.json` | `.cursor/skills/` | documented as loaded automatically; no setting documented |
| Codex CLI | `.codex/hooks.json`, `.codex/config.toml` | `.agents/skills/`, plus a short block on using cerne in `AGENTS.md` | detected automatically; restart Codex if it does not appear |
| Gemini CLI | `.gemini/settings.json`, `.gemini/.env` | `.gemini/skills/`, plus a short block on using cerne in `GEMINI.md` | only while the skill is enabled (`/skills list`, `/skills enable cerne-authoring`); asks your consent on activation |
| GitHub Copilot | `.github/hooks/cerne.json`, `.mcp.json` | `.claude/skills/` with Claude Code connected, else `.github/skills/` (never both), plus `.github/instructions/cerne.instructions.md` pointing at it | documented as available to the Copilot CLI, VS Code agent mode and the cloud agent; the agent invokes the skill when its description matches |
| Droid (Factory) | `.factory/settings.json`, `.factory/mcp.json` | `.agents/skills/` (the copy Codex reads too), plus a short block on using cerne in `AGENTS.md` | documented as a compatibility path for project skills; check `/skills` if it does not appear |

Some hooks cannot be hosted by a given agent's extension surface; the hook install prints them as `skipped`, with the manual step. The full table is in [Provider parity matrix](../provider-parity.md).

## Which agents are detected

`init` connects every agent it detects (its config folder in the project, or its executable on the `PATH`), Claude Code when it detects none, or exactly the ones `--agents` names. `cerne skill install` delivers the `cerne-authoring` guide to Claude Code when `.claude/` exists or no other agent is detected, and to every agent whose config folder exists in the project: `.cursor/`, `.codex/`, `.gemini/`, `.factory/`, and for Copilot one of `.github/copilot-instructions.md`, `.github/hooks/`, `.github/skills/` or `.github/agents/`, never `.github/` alone. They print one line per agent, including the ones not detected. `cerne hook install` wires the hooks the same way: Claude Code plus the agents detected, or the ones named in `--provider`.

## Codex sandbox profile

`cerne hook install --provider codex` adds a `cerne` profile to the project's `.codex/config.toml`:

- `default_permissions = "cerne"`, extending `:workspace`, that lets Codex write cerne's cache folder and your local backend folder. Paths use `~/`, so the file works on every machine of your team, and your own lines in the file are kept.
- Inside this project it replaces your own default profile; `-s`/`-P` on the command line still win.
- It writes nothing to the project file, and prints one snippet with all the folders for `~/.codex/config.toml` plus the alternative `codex --add-dir <folder>`, when the file already sets `default_permissions`, is not valid TOML, or a folder is specific to this machine (`CERNE_CACHE_DIR`, `XDG_CACHE_HOME`, a local backend outside your home).
- Only an explicit hook install writes it, never the automatic refresh.

## Cursor sandbox and MCP

`cerne hook install --provider cursor` writes two project files:

- **`.cursor/sandbox.json`.** It adds cerne's cache folders (`~/Library/Caches/cerne/<project id>` and `~/.cache/cerne/<project id>`) and a local backend inside your home to `additionalReadwritePaths`. Paths use `~/`, so the file works on every machine of your team; your own keys and paths are kept, and Cursor joins the file with your `~/.cursor/sandbox.json`. It writes nothing to the project file, and prints the block to merge into `~/.cursor/sandbox.json`, when the file is not valid JSON or a folder is specific to this machine (`CERNE_CACHE_DIR`, `XDG_CACHE_HOME`, a local backend outside your home).
- **`.cursor/mcp.json`.** It declares the `cerne mcp` server, so the agent reads the board and records knowledge through MCP calls instead of the shell ([MCP tools](mcp-tools.md)). It is the only project MCP file Cursor reads (it ignores the root `.mcp.json`). Your other servers are kept; a different `cerne` entry is left as it is.

Because the agent can edit `.cernerc`, only this command writes these files, never the automatic refresh at session start. It checks what `.cernerc` asks for: the cache needs a `project_id` that is one folder name, and a local backend is opened only when it is a git repository that is neither your home nor holds it.

## GitHub Copilot files

What lands in the project:

| File | What it is |
|---|---|
| `.github/hooks/cerne.json` | The hooks: the work gate (an edit is refused until you have started a unit of work), session context, provenance, the end-of-turn closeout, the board for subagents, the resume after a compaction and the notes that match a prompt. Wholly owned by cerne; a teammate's other files in `.github/hooks/` are untouched |
| `.github/skills/cerne-authoring/` | The authoring guide, with its references, when Claude Code is not connected; with it, Copilot reads `.claude/skills/` and cerne removes its own copies here |
| `.github/instructions/cerne.instructions.md` | A short instructions file that applies to every file (`applyTo: "**"`) and skips code review (`excludeAgent: "code-review"`); `.github/copilot-instructions.md` is never touched |
| `.github/instructions/cerne-review.instructions.md` | What Copilot code review reads instead (`excludeAgent: "cloud-agent"`): find the PR's card, check the diff against its numbered criteria (through `cerne mcp` or the description's `Acceptance criteria` section) and leave cerne's documentation process alone |
| `.mcp.json` | The `cerne mcp` server (the reading tools and the note, reference and runbook writes), merged into your existing file without disturbing other servers |
| `.github/extensions/cerne/extension.mjs` | The wake extension: when a channel message addresses an idle session, cerne writes one line to its socket and it opens a turn with `session.send`. The CLI runs it only with `--experimental`, the app without; both need a trusted folder and "Yes, and always allow" on its launch prompt. A session in allow-all is not woken, and `--allow-all-tools` alone is invisible to it (use `--yolo`). Wholly owned by cerne; commit it so app sessions get it |

Where it was verified: a live probe measured cerne on four surfaces, each with its version and date: the **Copilot CLI** (1.0.128, 2026-12-16), **VS Code** (1.151.0, 2026-12-18), the **Copilot app** (1.8.0, 2026-12-16) and the **cloud agent** (2026-12-18, cerne v0.20.0). The CLI and VS Code verified most rows; on the app the static registration rules, the end-of-turn closeout and the MCP server failed, and the notes matching the prompt, the document author, the subagent board and the guard against doubled hooks are degraded; the cloud run verified the environment, the MCP server, the authoring guide, the live board (for the agent and a subagent), the human gates, the document author and the session binding with cost, and left the static registration rules not run. VS Code means its default chat session ("New Chat"), which runs the Copilot harness and writes the session's `events.jsonl`; the earlier Local harness (the setting `chat.defaultToCopilotHarness` off) writes none, so there cerne gets no session id, a document it writes is recorded as `unknown` and `cerne cost` does not read its sessions. The cloud agent does not read `.mcp.json` and starts without cerne: `cerne hook install --provider copilot --cloud` writes `.github/workflows/copilot-setup-steps.yml` (it installs the pinned cerne, mounts the backend credential and runs `cerne pull`) and prints the MCP block to paste in the repository's settings, with its env. Those setup steps run only in GitHub Actions sessions; the default cloud sandbox starts without cerne. To redo that check on a surface: [Validate cerne on each Copilot surface](../how-to/validate-copilot-surfaces.md). The end-of-turn closeout, the subagent board, the resume after a compaction, the prompt notes and the document author (session and model read from the session's `events.jsonl`) were verified live on the Copilot CLI (1.0.128, 2026-12-16). Waking an idle session through the extension was verified end to end on the Copilot CLI (1.0.128, 2026-12-16); on the app (1.8.0, 2026-12-16) only the mechanism was probed (`session.send` opened a turn in an idle session), cerne's extension was not run; [Provider parity matrix](../provider-parity.md) lists what each provider hosts.

## Claude Code plugin

- **Only in cerne projects.** The plugin's hooks run only where the project root has a `.cernerc`; elsewhere they stay silent. When the CLI is missing, the session start prints how to install it.
- **No double hooks.** Where `init` or `cerne hook install` already put a hook script in `.claude/hooks/`, the project's copy runs and the plugin's steps aside. In those projects the authoring skill can be listed twice, as `cerne-authoring` and `cerne:cerne-authoring`, with the same text.
- **User or project scope.** In a project without cerne the MCP server still connects, with only the `guide` tool, so the agent can look up what cerne is and learns that `cerne init` starts a project. `--scope project` enables the plugin only where you ask for it.
- **Git hooks stay with the CLI.** A plugin cannot install git hooks: the commit trailer and the commit guard still come from `cerne hook install`.


## GitHub Copilot plugin

- **Only in cerne projects.** The plugin's hooks act only where the project root has a `.cernerc`; elsewhere they stay silent. When the CLI is missing, the session start prints how to install it.
- **The project install wins.** Where `cerne hook install --provider copilot` wrote `.github/hooks/cerne.json`, that file's hooks run and the plugin's step aside, so each hook runs once.
- **MCP through the session's folder.** The plugin's `cerne mcp` serves the cerne project found from the session folder Copilot passes in `COPILOT_SESSION_CWD`, climbing to its `.cernerc`. Without it, it serves the first root the client announces that holds a cerne project. With neither, it serves only the `guide` tool.
- **No copies under the plugin.** With the plugin in use, the automatic refresh does not write the `.github/` hooks, skills and instructions; `cerne hook install` and `cerne skill install` still write them when a team wants them committed for everyone. Git hooks (the commit trailer and the commit guard) come only from the CLI.
- **The Claude Code plugin does not change.** Both plugins live in this repository and share its marketplace; each agent reads its own.

Separately, some commands call a model themselves (see [Where your data goes](where-your-data-goes.md)). They can use the subscription CLI of Claude Code, Codex CLI or Gemini CLI, and, from v0.14.0, the Cursor CLI and the GitHub Copilot CLI. Of these, Claude Code is the one in daily use here.
