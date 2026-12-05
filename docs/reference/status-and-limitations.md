# Status and limitations

[Documentation map](../../README.md#where-to-start)

cerne is young and pre-1.0: commands and file formats can still change between releases. It has been built with itself since day one: the features [counted](../explanation/how-it-works.md) are this repository's own work, the earliest imported from its first case folders and the rest taken through the flow described here. Its code was written entirely by AI agents.

**Most exercised.** The lifecycle and its gates, `pull`/`push`/`sync`, lint, search, the dashboard and the Claude Code integration: this repository runs on them daily.

**Still changing quickly.** The dashboard's Brainstorming chat, the Cursor CLI and GitHub Copilot CLI model modes (new in v0.14.0), and the integrations with agents other than Claude Code.

**Known limitations.**

- The human gate keeps the configured agent from approving its own work; it is not access control. It refuses a process that carries `CERNE_ACTOR=agent`, which cerne sets up for agent sessions. A process without it, human or not, passes.
- Outside Claude Code, some hooks are degraded or missing (handoff through compaction, subagent context, the stop closeout on Gemini). The [parity matrix](../provider-parity.md) lists each one.
- `cerne cost` reads Claude Code transcripts only.
- Token figures in `cerne savings` and the budget of `cerne context` are bytes/4 estimates, not a tokenizer count.
- Without a `git` executable, the built-in fallback is much slower.

## Not yet

- **Semantic search.** Search is full-text (SQLite FTS5), with no embeddings.
- **Agents beyond the [five supported](agent-integrations.md).** OpenCode, for example, has no integration: it can read `.docs/` and run the CLI, without the hooks.

**What is measured, and what is not.** `cerne savings` measures the corpus reduction: the documents the agent searches against the full corpus. `cerne cost <id>` measures what a feature consumed, documents included. There is no side-by-side run of the same work with and without cerne, so the claim that reviewing a one-page spec before the build avoids rework is reasoning, not a measurement.

Feedback from early users shapes what comes next: please [open an issue](https://github.com/henriquesakata/cerne/issues) when you hit a rough edge.
