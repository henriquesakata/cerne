# What cerne does not do

[Documentation map](../../README.md#where-to-start)

A tool is often easier to judge by what it leaves out. What follows is left out by design; the gaps that are not by design are listed in [Status and limitations](../reference/status-and-limitations.md#not-yet).

- **It does not store your conversations with the agent.** What lasts becomes a document with a state: a spec, a decision, a note. `cerne cost` reads the agent's transcripts where the agent leaves them and keeps only which feature each session worked on and its token counts, never the text.
- **It does not run in the cloud.** No account, no hosted service, no usage telemetry: see [Where your data goes](../reference/where-your-data-goes.md).
- **It does not let the agent that wrote a spec approve it, nor accept its own delivery.** By default a second, fresh-context agent reviews the spec of a card a person asked for and that review approves it, when the change can be undone and is not structural (otherwise a person approves); acceptance is a human act (see [the lifecycle](how-it-works.md#the-lifecycle-and-where-the-human-decides)); a project can opt into `auto`.
- **It does not rewrite history.** A wrong conclusion gets an erratum appended. Superseded and rejected documents leave the agent's path and stay searchable.
- **It does not replace `CLAUDE.md` or `AGENTS.md`.** Fixed rules still belong there. cerne handles what has a lifecycle: work, decisions, and knowledge that can go stale.
- **It does not shrink the conversation.** Most of an agent's tokens are the conversation re-read at every step, with or without cerne; on one feature measured from its transcripts, cerne accounted for about 5% of what the agent re-read. What it reduces is the corpus the agent has to search, from every document to the current ones, which `cerne savings` measures.
- **It does not check your code against your decisions.** Lint checks the documentation. The closest it comes is `drift-suspect`: with module or component paths configured, it flags a shipped feature whose code changed since, so its spec may be stale.


## What is measured, and what is not

`cerne savings` measures the corpus reduction: the documents the agent searches against the full corpus. `cerne cost <id>` measures what a feature consumed, documents included. There is no side-by-side run of the same work with and without cerne, so the claim that reviewing a one-page spec before the build avoids rework is reasoning, not a measurement.
