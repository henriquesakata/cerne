# Agent integrations

[Documentation map](../../README.md#where-to-start)

cerne is built for Claude Code, Cursor, Codex CLI, Gemini CLI and GitHub Copilot, and has been used extensively only with Claude Code. Support for Cursor, Codex CLI and GitHub Copilot grew in November 2026 and passed each delivery's tests, but has seen little real use yet. "Supported" below means cerne installs the files; it does not mean the integration has been validated in daily use.

| Agent | What `init` / `cerne hook install` delivers | How it has been tested |
|---|---|---|
| **Claude Code** | Both skills in `.claude/skills/`, seven hooks and `CERNE_ACTOR=agent` in `.claude/settings.json` | **Extensively.** cerne is developed with it every day |
| **Cursor** | A rule in `.cursor/rules/cerne.mdc`, hooks, the authoring guide in `.cursor/skills/` | **Partially.** Light use; some hooks are degraded or not wired yet |
| **Codex CLI** | Hooks and `.codex/config.toml`, the guide in `.agents/skills/` plus a pointer in `AGENTS.md` | **Early testing.** Built from Codex's documentation; hands-on testing has only just started |
| **Gemini CLI** | `.gemini/settings.json` and `.gemini/.env`, the guide in `.gemini/skills/` plus a pointer in `GEMINI.md` | **Not tested.** Built from Gemini's documentation |
| **GitHub Copilot** | An instructions file in `.github/instructions/cerne.instructions.md`, hooks in `.github/hooks/cerne.json`, the guide in `.github/skills/` | **Early testing.** Hooks probed on Copilot CLI; VS Code agent mode and the cloud agent are not verified |
| **Any MCP client** | `cerne mcp` over stdio: reads, and records notes, references and runbooks (`--read-only` to only read) | Covered by automated tests through the MCP Go SDK client; not validated against specific clients |

"Delivered" means the file is in place: cerne cannot verify that an agent loads it. What each agent receives, its load condition and what degrades are in the [provider parity matrix](../provider-parity.md), generated from the installer's own table.

| Agent | Hooks | Authoring guide (`cerne-authoring`) | Load condition (agent's docs) |
|---|---|---|---|
| Claude Code | `.claude/hooks/`, `.claude/settings.json` | `.claude/skills/` | loaded automatically |
| Cursor | `.cursor/rules/cerne.mdc`, `.cursor/hooks.json` | `.cursor/skills/` | documented as loaded automatically; no setting documented |
| Codex CLI | `.codex/hooks.json`, `.codex/config.toml` | `.agents/skills/`, plus a one-line pointer in `AGENTS.md` | detected automatically; restart Codex if it does not appear |
| Gemini CLI | `.gemini/settings.json`, `.gemini/.env` | `.gemini/skills/`, plus a one-line pointer in `GEMINI.md` | only while the skill is enabled (`/skills list`, `/skills enable cerne-authoring`); asks your consent on activation |
| GitHub Copilot | `.github/hooks/cerne.json`, `.mcp.json` | `.github/skills/`, plus `.github/instructions/cerne.instructions.md` | see [GitHub Copilot](../how-to/connect-agents.md#github-copilot) |

Some hooks cannot be hosted by a given agent's extension surface; the hook install prints them as `skipped`, with the manual step. The full table is in [Provider parity matrix](../provider-parity.md).

## GitHub Copilot files

What lands in the project:

| File | What it is |
|---|---|
| `.github/hooks/cerne.json` | The hooks: the work gate (an edit is refused until you have started a unit of work), session context, provenance. Wholly owned by cerne; a teammate's other files in `.github/hooks/` are untouched |
| `.github/skills/cerne-authoring/` | The authoring guide, with its references |
| `.github/instructions/cerne.instructions.md` | A short instructions file that applies to every file (`applyTo: "**"`); `.github/copilot-instructions.md` is never touched |
| `.mcp.json` | The `cerne mcp` server (the reading tools and the note, reference and runbook writes), merged into your existing file without disturbing other servers |

Where it was verified: the hooks, the skill, the instructions and the MCP server were exercised on the **Copilot CLI** (1.0.112). **VS Code agent mode** and the **Copilot cloud agent** were not verified. The cloud agent does not read `.mcp.json`: its MCP servers are set in the repository's settings on GitHub, and `cerne hook install` prints the block to paste there. Some hooks cannot be hosted by Copilot's extension surface (for example the subagent and compaction ones); the install prints them as `skipped`, and [Provider parity matrix](../provider-parity.md) lists each one.

## Claude Code plugin

- **Only in cerne projects.** The plugin's hooks run only where the project root has a `.cernerc`; elsewhere they stay silent. When the CLI is missing, the session start prints how to install it.
- **No double hooks.** Where `init` or `cerne hook install` already put a hook script in `.claude/hooks/`, the project's copy runs and the plugin's steps aside. In those projects the authoring skill can be listed twice, as `cerne-authoring` and `cerne:cerne-authoring`, with the same text.
- **User or project scope.** In a project without cerne the MCP server still connects, with only the `guide` tool, so the agent can look up what cerne is and learns that `cerne init` starts a project. `--scope project` enables the plugin only where you ask for it.
- **Git hooks stay with the CLI.** A plugin cannot install git hooks: the commit trailer and the commit guard still come from `cerne hook install`.

Separately, some commands call a model themselves (see [Where your data goes](where-your-data-goes.md)). They can use the subscription CLI of Claude Code, Codex CLI or Gemini CLI, and, from v0.14.0, the Cursor CLI and the GitHub Copilot CLI. Of these, Claude Code is the one in daily use here.
