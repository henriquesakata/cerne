## Research: record what you looked up, so the next session can compare

A research is a dated record of something an agent looked up: the question, how it searched, what it found and what it looked for without finding. Without it, only the references survive and the next agent that asks the same thing starts from zero. A research is not a note (a note is current truth, retired when stale) and not a reference (a reference is one source): it stays as it was, as history to compare with.

A research is not only a web search. An investigation without the web — logs, a heap or thread dump, the code, a screenshot of an error — is a research too: its `## Method` names those sources (which log and time window, which command, which `file:line`, which screenshot), its `## Findings` what they showed, its `## Gaps` what was not verified. When it concludes a work, add `--informs W-NNNN`: `cerne show W-NNNN` lists it, and the work's `done --note` cites the Q- (`work-and-handoffs.md`).

**Before researching**, look for what is already there:

```
cerne search "<topic>"          # finds a research by its question and its body
cerne research list [--component <c>]   # newest first: id, date, question, sources, what it follows
cerne show Q-NNNN               # question, date, actor, body, sources, follows, followed by
```

An earlier research does not forbid a new one: a new search can find what the earlier one did not. Read it, then research what is missing or doubtful.

**After researching**, record it, with the sources already registered as references (`reference new --informs ...`, see `external-sources.md`):

```
cerne research new "<the question>" --file <body.md> --sources R-NNNN,R-NNNN \
    [--follows Q-NNNN:complements|confirms|contradicts] [--informs F-NNNN,I-NNNN,W-NNNN] [--facet <f>] [--component <c>]
```

- The question is the title. The body has three sections, in the documents' language (`## Method`, `## Findings`, `## Gaps`; pt-BR `## Método`, `## Achados`, `## Lacunas`). Without real content under all three the command refuses, writes nothing and prints the model.
- **Gaps are the point**: what you searched for and did not find, what you did not check. "None" is a valid gap section; an empty one is not.
- **When you tested something**, `## Method` says the strategy you tested and `## Gaps` the strategies you did not test that could change the result, so a later agent can tell a bad idea from a bad strategy. A body without them is still accepted.
- **Testing an idea**: record it with `--informs I-NNNN` (`ideas-pendings.md`).
- `--sources` takes the references that moved the conclusion (each gains the research in its `informs`). A page that did not deserve a reference goes as a URL in the body; `lint` does not flag URLs in a research.
- `--follows` ties the new research to an earlier one and names the relation: `complements` (adds), `confirms` (same result), `contradicts` (a different result). Repeat it for more than one. The earlier research is never changed, and `cerne show` of it lists the new one under `followed by`.
- A similar question only warns on stderr and suggests `--follows`: it is never refused.
- No edit and no retire. A mistake in the record itself (a source it did not read, a wrong number, a version) takes a dated erratum, `cerne research errata Q-NNNN "<text>"`; new evidence that changes the conclusion is a new research that contradicts it (`--follows`). Only its tags change: `cerne research retag Q-NNNN --facet <f> --component <c>` (like `note retag`; `--force` for a component close to an existing one).
- The research records who made it: `cerne show Q-NNNN` prints `written by <provider/model> (effort <level>)` when the agent ran in Claude Code (the effort comes from its transcript; other tools record none).
- A research is not materialized in `.docs/` and not in `CONTEXT.md`, but `cerne context <id>` lists, by id and title, the ones the card or its epic cites or that inform it (and those of the ideas promoted or linked to it), and counts the others that share a component with the task, printing the `research list --component` that lists them; it is reached by `search`, `ask`, `brief`, `show` and `list`, and `[[Q-NNNN]]` links to it.
- An agent without a shell records it with the MCP tool `research_new`.

At the end of a turn with three or more `WebSearch`/`WebFetch` calls and no research recorded, the Claude Code stop hook reminds you once per session. An investigation bound to a work has its own reminder, about its log (`work-and-handoffs.md`).
