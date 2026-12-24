# Where your data goes

[Documentation map](../../README.md#where-to-start)

Everything cerne sends or stores, by what it is. What cerne sends on its own, the three version checks: [No hosted service](no-hosted-service.md).

| What | Where it goes | When |
|---|---|---|
| Specs, plans, results, decisions, notes, runbooks, references, the event log | The backend git repository you chose: a folder on your machine, a git server you host, or a private repository on a hosting service | Always. It is the only place cerne stores your documentation. `cerne ui` syncs with it every 15 s by default (`--pull-interval`) |
| The latest release tag and, when it is newer, its binary and `SHA256SUMS` | The cerne repository on GitHub, or the `CERNE_BASE_URL` you set. Under Homebrew, `brew upgrade` asks the tap instead | Only when you run `cerne update`, never with `--check` |
| The latest release tag, asked by an agent's session start; nothing is downloaded | The cerne repository on GitHub, or the `CERNE_BASE_URL` you set | About once every 24 hours per machine, only with `update.notify` on (off by default) and never with `CERNE_NO_UPDATE_NOTIFIER` or `CI` set. One agent per machine hears of each version |
| The latest release tag, read by the panel; on the Update button, the same download as `cerne update` | The cerne repository on GitHub, or the `CERNE_BASE_URL` you set. Under Homebrew, the button runs `brew upgrade` | While `cerne ui` runs: when it starts and every 24 hours while it is open, unless `ui.update_check` is off. The download only when you press **Update** |
| The knowledge record of a delivered card: cerne version, `notes.suggest_max`, the ids of the notes shown, cut and opened and of the other documents and cards opened, why each note appeared (with the project files that brought it up), and search counts. No text of a search, prompt or command, no session id, no person's name | Your own backend git repository, in the event log, and nowhere else | When `cerne feature complete` concludes a feature, bug or task that was worked on this machine, unless `usage.card_record` is off (on by default). A person turns it off with `cerne settings set usage.card_record false --scope project` or in Settings in `cerne ui`; records already written stay |
| `.docs/`, the search index, the cached backend clone | Your disk | Always. All are rebuilt from the backend |
| The dashboard | Served by the binary on `127.0.0.1:7717`, with every asset embedded | While `cerne ui` runs |
| Prompts for `cerne ask`, the authoring helpers, `compile`, `import --agent` and the Brainstorming chat | With no `llm.mode` set, the first subscription CLI cerne finds on your `PATH` (`claude`, `codex`, `gemini`, then `cursor-agent`), so the prompt goes to that vendor under your subscription. With an API key or a gateway set in Settings › AI, to that provider (Anthropic, OpenAI, Gemini, OpenRouter or any OpenAI-compatible endpoint, including a local one). With `llm.mode` set to `delegation`, nowhere: the agent you already run answers | Only when you use those features. Settings › AI shows which mode is in use and where that choice came from |
| PR/MR lookups for a feature's delivery commit | Your forge, through `gh` or `glab`, or the Gitea API | Only when `[delivery]` is configured in `.cernerc` |
| The public title and summary, id and state of a card a human mirrored | The issue tracker named in `mirror.trackers`: GitHub through `gh`, GitLab (gitlab.com or self-hosted) through `glab`, Gitea through its API with the login `git credential` holds for the host, Trello through `api.trello.com` with the API key and token `git credential` holds for that host, Jira Cloud or Data Center through its REST API with the login `git credential` holds for the site | Only after `cerne feature mirror`, with `mirror.enabled` on. Off by default |
| The list of open issues of each tracker in `mirror.trackers`, read only | The same tracker, through `gh`, `glab`, or the Gitea, Trello or Jira API | Only when you press **Check now** in the Mirror tab of `cerne ui`, a read-only view of the mirrored cards, their imported ideas and the commits citing each card, plus the last `cerne mirror sync` on this computer. Opening the tab calls nothing |
| Traces | An OTLP endpoint you set (`[telemetry] otlp_endpoint` or `OTEL_EXPORTER_OTLP_ENDPOINT`) | Off by default. Prometheus metrics are exposed on the local server and sent nowhere |
| Webhook notifications on state transitions | A URL you set | Off by default |

To keep everything inside your network, see [Keep your data on your network](../how-to/keep-data-on-your-network.md).

**Dependencies.** None at runtime. `git` is recommended for speed. Optional: an agent CLI or an API key for the LLM layer, and `gh`/`glab` for delivery lookups and the issue mirror. Building from source needs Go (the version in `go.mod`) and, for the UI, Node 24.
