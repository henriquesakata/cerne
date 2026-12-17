# Connect your agents

[Documentation map](../../README.md#where-to-start)

`init` connects every agent it finds, by its folder in the project or its executable on your `PATH`, and Claude Code when it finds none; `cerne init --agents claude,copilot` picks the list yourself. To connect an agent later, run these two commands in your project, keeping in `--provider` only the agents you use:

<!-- quickstart -->
```bash
cerne hook install --provider cursor,codex,gemini,copilot,droid
cerne skill install
```

The first installs the hooks and, where the agent takes one, the MCP server. The second delivers the authoring guide. Both print one line per agent; a hook an agent cannot host is printed as `skipped`, with the manual step. What lands in each agent's folders: [Agent integrations](../reference/agent-integrations.md).

cerne cannot check that an agent loads what it installed, so ask yours once: "What does cerne's authoring guide tell you to do when I ask for a feature?"

## Codex

Codex runs every command in a sandbox that writes only your project, `/tmp` and `$TMPDIR`, so out of the box every cerne command fails inside it.

1. Run `cerne hook install --provider codex`. It writes a `cerne` profile to the project's `.codex/config.toml` that lets Codex write cerne's cache and your local backend ([what the profile holds](../reference/agent-integrations.md#codex-sandbox-profile)). If it prints a snippet instead, paste the snippet into `~/.codex/config.toml`, or start Codex with `codex --add-dir <folder>` for each folder it names.
2. Trust the project, because Codex reads `.codex/` only in a trusted project. Add this to `~/.codex/config.toml` (the install prints it with your path):

   ```toml
   [projects."/path/to/your/project"]
   trust_level = "trusted"
   ```

3. Check it from inside a Codex session: `printenv CERNE_ACTOR` prints `agent`, and `cerne next` runs with no permission error.

To reach a remote backend or the AI layer from inside Codex, open its network: [Agent sandboxes](agent-sandboxes.md#codex).

## Cursor

Cursor runs an agent command that is not on your allowlist in a sandbox that writes only the workspace and `/tmp`. A chained command (`cerne next && git status`) or a pipe falls into it, and cerne fails there, even to read, with `open ~/Library/Caches/cerne/<project>/repo.lock: operation not permitted`.

1. In your own terminal, not in Cursor's agent (Cursor does not let its agent write `.cursor/*.json`), run `cerne hook install --provider cursor`. It adds cerne's folders to the project's `.cursor/sandbox.json` and declares the `cerne mcp` server in `.cursor/mcp.json`, and its output names each path it added ([what it writes](../reference/agent-integrations.md#cursor-sandbox-and-mcp)).
2. If it prints a block instead, merge the block into `~/.cursor/sandbox.json`.

To reach a remote backend from inside Cursor, open the network for its host: [Agent sandboxes](agent-sandboxes.md#cursor).

## GitHub Copilot

`init` detects Copilot when `.github/` already holds `copilot-instructions.md`, `hooks/`, `skills/` or `agents/`, or when `copilot` is on your `PATH`; `cerne init --agents copilot,…` connects it either way. Copilot reads the authoring skills from one folder: `.claude/skills/` when Claude Code is connected, else `.github/skills/`, never both. To connect it after `init`, keep `copilot` in the `--provider` list of the commands at the top of this page: the hook install creates `.github/hooks/`, and `cerne skill install` then finds Copilot.

A channel message wakes an idle Copilot session through `.github/extensions/cerne/extension.mjs`, which the hook install writes; commit it so app sessions get it. The CLI runs it only with `--experimental`, the app without, and both need a trusted folder and "Yes, and always allow" on its launch prompt. A session in allow-all is not woken. `--allow-all-tools` alone is invisible to the extension: with the channel, use `--yolo` for allow-all. Each wake costs one premium request.

For the Copilot cloud agent, which does not read `.mcp.json` and starts without cerne:

1. Run `cerne hook install --provider copilot --cloud` and commit `.github/workflows/copilot-setup-steps.yml`. GitHub runs it before each cloud agent session: it installs the cerne release that wrote it, mounts the backend credential and runs `cerne pull`.
2. In the repository's settings, under Secrets and variables → Agents, create `CERNE_DOCS_DEPLOY_KEY` with a deploy key that can write to the backend (or `CERNE_GIT_TOKEN` and `COPILOT_MCP_CERNE_GIT_TOKEN` for an https backend).
3. Paste the MCP block the command prints into Settings → Copilot → MCP servers, and add the backend host it names under Settings → Copilot → Internet access → Custom allowlist (the Copilot in the cloud section).

The setup steps run only in GitHub Actions sessions: pick Actions, not Cloud, in the environment selector when you start the session. A session in the default cloud sandbox starts without cerne. The pull step also writes cerne's agent guide before the session starts and keeps it out of the agent's commits.

To measure what cerne delivers on each Copilot surface, and redo the measurement on a new version: [Validate cerne on each Copilot surface](validate-copilot-surfaces.md).

Using the Copilot CLI as the model cerne itself calls is a separate setup: [Copilot as cerne's AI provider](copilot-as-llm-provider.md).

## GitHub Copilot plugin

This repository is also a GitHub Copilot plugin, in the Agent Plugins format. The plugin brings the authoring skills, the session hooks and the `cerne mcp` server to every repository you open, without `cerne hook install` in each one. It does not bring the binary: [install the `cerne` CLI](../../INSTALL.md) first, from a release newer than v0.19.0. Without the binary, the session start says how to install it. From a shell:

```text
copilot plugin marketplace add henriquesakata/cerne
copilot plugin install cerne@cerne
```

In VS Code, run **Chat: Install Plugin from Source** from the command palette and give it the repository URL. `copilot plugin list` shows it installed. How the plugin behaves next to the files `cerne hook install` writes: [Agent integrations](../reference/agent-integrations.md#github-copilot-plugin).

## Claude Code plugin

This repository is also a Claude Code plugin marketplace. The plugin brings the same skills and hooks that `init` installs, read from the files the binary embeds, plus the `cerne mcp` server, which `init` does not set up for Claude Code. It does not bring the binary: [install the `cerne` CLI](../../INSTALL.md) first. Inside Claude Code:

```text
/plugin marketplace add henriquesakata/cerne
/plugin install cerne@cerne
```

On Claude Code 2.1.275 or later, one line does both: `/plugin install cerne --marketplace henriquesakata/cerne`. From a shell, run `claude plugin marketplace add henriquesakata/cerne`, then `claude plugin install cerne@cerne --scope project`. How the plugin behaves next to the hooks `init` installed: [Agent integrations](../reference/agent-integrations.md#claude-code-plugin).
