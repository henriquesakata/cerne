# Search, and when to compile the wiki

[Documentation map](../../README.md#where-to-start)

Use `cerne search "<words>"` when you know a word from the thing you want. Use `cerne ask "<question>"` for a question in plain language; it ranks the sources and cites them. `cerne brief` is the cheap map of every entity: `id  state  title`. `cerne guide "<question>"` answers how to use cerne itself.

The wiki is a per-module summary written from your current docs. You do not need it on day one. Compile when the project has a few accepted features or an import you want summarized:

```bash
cerne compile
```

```text
1 page(s) to compile (prompts in .docs/wiki/.pending/):
  project → .docs/wiki/.pending/project.md
Contract in .docs/wiki/.pending/manifest.json: write each response_path (echoing run_id: <id> in the frontmatter) and run 'cerne compile --ingest'.
```

A page covers what is in progress and the most recent deliveries, accepted ones included, up to a fixed size. When some do not fit, the page says how many under its title, and `cerne search` finds them. A page whose module has no feature left is removed by the next compile.

Whether `compile` calls a model itself is in [How compile picks a model](../reference/how-compile-picks-a-model.md).
