# How compile picks a model

[Documentation map](../../README.md#where-to-start)

Whether `compile` calls a model itself depends on `llm.mode`. With none set, it uses the first subscription CLI it finds on your `PATH` (`claude`, `codex`, `gemini`, then `cursor-agent`), or the API key set in Settings, and writes the pages itself; if that CLI is not logged in, it fails and says so. With `llm.mode` set to `delegation` (`cerne settings set llm.mode delegation --scope host`), or no CLI and no key, it only writes the prompts, as shown in [Search, and when to compile the wiki](../how-to/search-and-compile.md). Your agent answers them, then you run `cerne compile --ingest`. Running it again only redoes the pages whose inputs changed.
