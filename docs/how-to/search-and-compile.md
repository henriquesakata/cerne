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

Whether `compile` calls a model itself depends on `llm.mode`. With none set, it uses the first subscription CLI it finds on your `PATH` (`claude`, `codex`, `gemini`, then `cursor-agent`), or the API key set in Settings, and writes the pages itself; if that CLI is not logged in, it fails and says so. With `llm.mode` set to `delegation` (`cerne settings set llm.mode delegation --scope host`), or no CLI and no key, it only writes the prompts, as above. Your agent answers them, then you run `cerne compile --ingest`. Running it again only redoes the pages whose inputs changed.
