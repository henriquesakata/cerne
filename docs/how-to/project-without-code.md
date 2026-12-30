# A project without code

[Documentation map](../../README.md#where-to-start)

For a project that only keeps knowledge (research, articles, posts, videos), mark it at `init`:

```bash
cerne init --name my-notes --knowledge
```

The end of `init`, `cerne next` and the Dashboard then show knowledge first steps instead of the feature ones: let your agent interview you about the project, save what you learned as a note (`cerne note new`), register a source (`cerne reference new "<title>" --url <url>`, with `--fetch` to record the page's text), and ask across all of it (`cerne ask "<question>"`). A video is registered from its transcript (`--file`), and a repeated routine, such as how a post gets published, fits a runbook (`cerne runbook new`). `cerne guide "runbook template to save a video"` gives a ready one for a video, and there is another for a social network post: ask your agent to register the one you want.

## What your agent is told

Each session starts with rules made for a base, on Claude Code and on the other agents:

- it consults the base before it answers, and says which part came from it;
- what you ask it to keep, it records; what it concluded by itself, it offers, and records only after your yes;
- each thing has its place: "see it later" is an idea, a source is a reference, a comparison is research, what was learned is a note, a choice and its why is a decision, steps that repeat are a runbook.

An existing knowledge project gets these rules when you update cerne.

## Ideas

The Ideas screen of `cerne ui` holds what you left for later. An idea is not checked knowledge, so it never enters the results of `cerne search` or the sources of `cerne ask`; both say when there are ideas on the subject. There is no Promote button: turn an idea into a note, or drop it.

## What `init --knowledge` changes

- It turns the feature flow off (`features.enabled`): the kanban and the other card screens leave the menu, and `cerne feature new` refuses. `cerne settings set features.enabled true --scope project` brings them back.
- In a git repository it turns `push_pin` on: once the repository has an `origin`, and with the project at its root, cerne pushes the `docs.lock` commit by itself, only when no commit of yours waits to be pushed. Each write that changes a document then takes a few seconds more. Undo with `cerne settings set push_pin false --scope project`.

An existing project turns the mark on with `cerne settings set project.knowledge true --scope project`, which changes no other key; `cerne next` then suggests `push_pin`.
