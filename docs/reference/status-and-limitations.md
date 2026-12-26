# Status and limitations

[Documentation map](../../README.md#where-to-start)

cerne is young and pre-1.0: commands and file formats can still change between releases. It has been built with itself since day one: the features [counted](layers-and-roles.md) are this repository's own work, the earliest imported from its first case folders and the rest taken through the flow described here. Its code was written entirely by AI agents.

**Most exercised.** The lifecycle and its gates, `pull`/`push`/`sync`, lint, search, the dashboard and the Claude Code integration: this repository runs on them daily.

**Still changing quickly.** The dashboard's Brainstorming chat, the Cursor CLI and GitHub Copilot CLI model modes (new in v0.14.0), and the integrations with agents other than Claude Code.

**Known limitations.**

- The human gate keeps the configured agent from approving its own work; it is not access control. It refuses a process that carries `CERNE_ACTOR=agent`, which cerne sets up for agent sessions. A process without it, human or not, passes.
- Outside Claude Code, some hooks are degraded or missing, and which ones depends on the agent. The [parity matrix](../provider-parity.md) lists each one.
- `cerne cost` reads Claude Code transcripts, Copilot CLI session logs and Codex rollouts only; Codex tokens carry no money value and no time.
- Token figures in `cerne savings` and the budget of `cerne context` are bytes/4 estimates, not a tokenizer count.
- Without a `git` executable, the built-in fallback is much slower.

## Not yet

- **Semantic search outside `cerne ask`.** `cerne ask` can also order by embedding similarity, off by default and local, through Ollama. `cerne search` and `cerne context` are full-text only (SQLite FTS5).
- **Agents beyond the [six supported](agent-integrations.md).** OpenCode, for example, has no integration: it can read `.docs/` and run the CLI, without the hooks.

- **Proof that an agent delivers better with cerne.** We ran four tasks with and without it, and every criterion passed on both sides, so the [experiment](../benchmark/README.md) could not tell them apart.

What the numbers do and do not measure is in [What is measured, and what is not](../explanation/what-cerne-does-not-do.md#what-is-measured-and-what-is-not).

Feedback from early users shapes what comes next: please [open an issue](https://github.com/henriquesakata/cerne/issues) when you hit a rough edge.
