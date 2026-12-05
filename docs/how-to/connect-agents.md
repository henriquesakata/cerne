# Connect your agents

[Documentation map](../../README.md#where-to-start)

`init` connects Claude Code on its own. For the others, add the provider and then the skill:

<!-- quickstart -->
```bash
cerne hook install --provider cursor,codex,gemini,copilot,droid
cerne skill install
```


Pick only the providers you use. What each one receives is in [Agent integrations](../reference/agent-integrations.md).

`init` and `cerne skill install` deliver the `cerne-authoring` guide to Claude Code and to every agent whose config folder exists in the project (`.cursor/`, `.codex/`, `.gemini/`; for Copilot, one of `.github/copilot-instructions.md`, `.github/hooks/`, `.github/skills/` or `.github/agents/`, never `.github/` alone), and print one line per agent, including the ones not detected. "Delivered" means the file is in place: cerne cannot verify that an agent loads it, so each line adds what the agent's own docs say about loading. `cerne hook install` wires the hooks the same way (Claude Code plus detected agents).

Some hooks are degraded on some agents. `cerne hook install --provider cursor` says which ones it skipped and why; the [provider parity matrix](../provider-parity.md) lists all of them. cerne cannot check that an agent loads what it installed, so ask yours once: "What does cerne's authoring guide tell you to do when I ask for a feature?"

## Codex

Codex runs every command in a sandbox that writes only your project, `/tmp` and `$TMPDIR`. cerne keeps its cache and a local backend in your home, so out of the box every cerne command fails inside Codex. `cerne hook install --provider codex` fixes that in two steps:

- It adds a `cerne` profile to the project's `.codex/config.toml` (`default_permissions = "cerne"`, extending `:workspace`) that lets Codex write cerne's cache folder and your local backend folder. Paths use `~/`, so the file works on every machine of your team, and your own lines in the file are kept. The project's `default_permissions = "cerne"` replaces your own default profile inside this project; it extends `:workspace`, and `-s`/`-P` on the command line still win. If the file already sets `default_permissions`, if it is not valid TOML, or if any folder is specific to this machine (`CERNE_CACHE_DIR`, `XDG_CACHE_HOME`, a local backend outside your home), the install writes nothing to the project file and prints one snippet with all the folders to paste into `~/.codex/config.toml`, plus the alternative `codex --add-dir <folder>`.
- Codex reads `.codex/` only in a trusted project, and the install tells you so. Trust the project by adding this to `~/.codex/config.toml` (the install prints it with your path):

```toml
[projects."/path/to/your/project"]
trust_level = "trusted"
```

Check it from inside a Codex session: `printenv CERNE_ACTOR` prints `agent`, and `cerne next` runs with no permission error.

The sandbox also cuts the network, because `:workspace` has none. Inside Codex, `cerne pull` and `cerne push` with a remote backend (SSH or HTTPS) and the AI layer (`plan draft`, `result draft`, `ask`, `compile`, which call your subscription CLI and fail with `Not logged in`) fail, and cerne's error says the Codex sandbox may be cutting the network. To open it, run `cerne hook install --provider codex --network`: it adds `[permissions.cerne.network]` with `enabled = true` to the profile, also in a project that already has it. This opens the whole network to the agent in this project, because Codex has no domain list. That is why it is never the default, and `cerne init` never suggests it. To turn it off, set `enabled = false` (or delete the table) in `.codex/config.toml`.

## Cursor

Cursor runs an agent command that is not on your allowlist in a sandbox that writes only the workspace and `/tmp` and denies the network. A chained command (`cerne next && git status`) or a pipe falls into it, and cerne fails there, even to read, with `open ~/Library/Caches/cerne/<project>/repo.lock: operation not permitted`. `cerne hook install --provider cursor`, run in your own terminal (Cursor does not let its agent write `.cursor/*.json`), fixes the folders and connects the MCP server:

- It adds cerne's cache folders (`~/Library/Caches/cerne/<project id>` and `~/.cache/cerne/<project id>`) and a local backend inside your home to `additionalReadwritePaths` in the project's `.cursor/sandbox.json`, and its output names each path it added. Paths use `~/`, so the file works on every machine of your team; your own keys and paths are kept, and Cursor joins the file with your `~/.cursor/sandbox.json`. If the file is not valid JSON, or a folder is specific to this machine (`CERNE_CACHE_DIR`, `XDG_CACHE_HOME`, a local backend outside your home), the install writes nothing to the project file and prints the block to merge into `~/.cursor/sandbox.json`.
- Because the agent can edit `.cernerc`, only this command writes the file, never the automatic refresh at session start, and it checks what `.cernerc` asks for: the cache needs a `project_id` that is one folder name, and a local backend is opened only when it is a git repository that is neither your home nor holds it.
- It declares the `cerne mcp` server in `.cursor/mcp.json`, the only project MCP file Cursor reads (it ignores the root `.mcp.json`), so the agent reads the board and records notes, references and runbooks through MCP calls instead of the shell. Your other servers are kept; a different `cerne` entry is left as it is.

The sandbox also denies the network, so inside Cursor `cerne pull` and `cerne push` with a remote backend fail, and cerne's error says the Cursor sandbox may be cutting the network. Run `cerne hook install --provider cursor --network`: it adds only the backend's host (`github.com` for `git@github.com:you/docs.git`) to `networkPolicy.allow`, sets no `default`, and writes nothing (saying which entry) when an entry of your `networkPolicy.deny` could match the host: the host itself, `*`, a `*.` wildcard, an IP or a CIDR. With a local backend there is no host to allow, so nothing opens. The AI layer (`plan draft`, `ask`, `compile`) calls your provider's hosts, which you add to `networkPolicy.allow` yourself.

## GitHub Copilot

There are two separate things, and you can use either one without the other: Copilot as the agent that works in your project, and the Copilot CLI as the model cerne itself calls.

**As the project's agent.** `init` detects Copilot only when `.github/` already holds `copilot-instructions.md`, `hooks/`, `skills/` or `agents/`, so ask for it explicitly:

```bash
cerne hook install --provider copilot   # hooks and MCP
cerne skill install                     # the authoring guide and instructions
```

**As cerne's AI provider.** Commands that call a model (`cerne ask`, the draft commands, the dashboard's chat) can use your Copilot subscription through the Copilot CLI, with no API key:

```toml
# .cernerc
[llm]
mode = "copilot-cli"
```

Install the Copilot CLI and sign in once with `copilot login`. cerne runs it with every tool, MCP server and instruction file turned off, in an empty temporary folder and a throwaway `COPILOT_HOME`, so it only answers the prompt. On macOS the login lives in the keychain and carries over. On Linux and Windows the stored login may not be visible to that throwaway home: export `COPILOT_GITHUB_TOKEN` (a token with Copilot access) instead. By default Copilot picks the model (`auto`); set `llm.model` only to a model your subscription actually offers, because the CLI cannot list them and refuses one it does not offer.

## Claude Code plugin

This repository is also a Claude Code plugin marketplace. The plugin brings the same skills, hooks and MCP server that `init` installs, read from the files the binary embeds. It does not bring the binary: [install the `cerne` CLI](../../INSTALL.md) first. Inside Claude Code:

```text
/plugin marketplace add henriquesakata/cerne
/plugin install cerne@cerne
```

On Claude Code 2.1.275 or later, one line does both: `/plugin install cerne --marketplace henriquesakata/cerne`. From a shell, run `claude plugin marketplace add henriquesakata/cerne`, then `claude plugin install cerne@cerne --scope project`.
