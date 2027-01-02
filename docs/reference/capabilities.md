# Capabilities

[Documentation map](../../README.md#where-to-start)

| Area | What cerne does |
|---|---|
| **Lifecycle and governance** | Gated feature lifecycle with human approve and accept; epics, tasks and bug reports on the same lifecycle; ideas (`I-`) triaged before they become demand; pendings (`P-`) for known delivery debts; a capability taxonomy (`C-`) of what the product does; the optional Gauntlet. |
| **Decisions and knowledge** | ADRs with supersession and periodic review, notes and conventions, runbooks, references as provenance, errata on concluded work. |
| **Context for agents** | The `.docs/` projection and `CONTEXT.md`, the map of what is live; cheap views of what is live for priming (`cerne brief`, `cerne status --active`, `cerne next`), with finished work counted; `cerne status --person`, the short board and one card with the link to its document, for a person reading from the phone; `cerne context <id>`, the package of one task within a token budget; `cerne show <id>` for any entity, projected or not. |
| **Search and Q&A over history** | Full-text search (SQLite FTS5) over everything, rejected and superseded included. `cerne ask` answers with citations, or returns only the sources. `cerne graph` exports the relationships between entities. |
| **Deterministic lint** | Rules over state, not prose: references to superseded decisions, broken links, orphans, missing gate documents, results without evidence, unregistered sources, stale decisions and notes, duplicate live features, epics out of step with their children. `cerne drift` flags implemented features whose code changed since. |
| **Parallel agents** | Per-document 3-way merge on `pull`, auto-rebase on `push`, `cerne sync` as one forward path, a conflict-free `docs.lock` across branches and worktrees, work entries and handoffs, commit-message checks through git hooks. |
| **Dashboard** | `cerne ui`: what waits on you, the kanban board, epics, decisions, conventions, agent activity, flow metrics, token costs, lint debts, corpus reduction, settings. English and Portuguese. |
| **Measurement** | `cerne savings` (the corpus reduction: full corpus vs the documents the agent searches), `cerne stats` (lead time, cycle time, throughput from the event log), `cerne cost` (tokens a feature consumed, read from Claude Code transcripts and Copilot CLI session logs), `cerne cost compare` (what each model and effort cost in each role, next to the rework of the cards). |
| **Adoption** | `cerne init`, `cerne import --agent`, `cerne demo`, documents in English or Portuguese, an optional Open Knowledge Format–compatible projection (`cerne pull --okf`). |
