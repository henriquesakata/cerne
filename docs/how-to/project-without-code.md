# A project without code

[Documentation map](../../README.md#where-to-start)

For a project that only keeps knowledge (research, articles, posts, videos), mark it at `init`:

```bash
cerne init --name my-notes --knowledge
```

The end of `init`, `cerne next` and the Dashboard then show knowledge first steps instead of the feature ones: let your agent interview you about the project, save what you learned as a note (`cerne note new`), register a source (`cerne reference new "<title>" --url <url>`, with `--fetch` to record the page's text), and ask across all of it (`cerne ask "<question>"`). A video is registered from its transcript (`--file`), and a repeated routine, such as how a post gets published, fits a runbook (`cerne runbook new`). The mark hides nothing: features, gates and the kanban are still there when you need them. An existing project turns it on with `cerne settings set project.knowledge true --scope project`.
