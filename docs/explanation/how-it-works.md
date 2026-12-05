# How it works

[Documentation map](../../README.md#where-to-start)

## History, state and context are kept apart

```mermaid
flowchart LR
    B[("Backend git repo<br>entities + markdown + event log<br><b>source of truth</b>")]
    D[".docs/ in your project<br>current state only<br>gitignored"]
    L["docs.lock<br>committed pin<br>code ↔ docs"]
    A(["AI agent"])
    H(["You"])

    B -- "cerne pull" --> D
    D -- "cerne push" --> B
    B -.-> L
    D --> A
    H -- "approve / accept" --> B
```

- **History: the backend.** A plain git repository you own, separate from your code's: a folder on your machine, a git server you run, or a private repository on GitHub or GitLab. Entities are JSON, document content is markdown, and every state transition is an event in an NDJSON log. Nothing is deleted: rejected features and superseded decisions stay, with the reason they left.
- **State: lifecycle data.** Every feature, decision, note, runbook and reference has a state that only a gated command can change (`cerne feature approve`, `cerne decision supersede`…). A document never declares its own status.
- **Context: the `.docs/` projection and the task package.** `cerne pull` writes a gitignored `.docs/` folder with a generated `CONTEXT.md`, the map of what is live (features not yet done, epics with a live child, active decisions and runbooks, the work in progress, and the components of the active notes, within 16 KB; done features are a count), and the documents of live entities only: features still in candidate, approved or in development, active decisions, runbooks and notes, current references. The documents of implemented and done features stay in the backend. Rejected and superseded work does not appear at all. For one task, `cerne context <id>` is its package: its stage document whole, its epic, and the notes, decisions and sources that inform it (linked, matching a path its plan cites, sharing a component, or ranked by the search index), within a token budget: the notes and decisions linked to the task come with their body, the rest as id, title and one-line gist.

Keeping history does not mean the agent reads it. This is what reaches an agent, and how:

| Layer | What it holds | How the agent gets it |
|---|---|---|
| Backend | Everything ever written, in every state | Never automatically. On demand, through `cerne search`, `cerne ask` and `cerne show <id>` |
| `.docs/` | The current state only | Files on disk. The installed skill tells the agent to start with `cerne next` and keeps `CONTEXT.md` as the map of what is live, read when it needs the map |
| Task package | One task's document, its epic and what informs it: the linked notes and decisions with their body, the rest as id, title and gist | `cerne context <id>` on demand. Starting a task (`cerne feature start`, `cerne work start --ref`, `cerne handoff take`) prints the index of the notes that inform it and that command, and a subagent of the session gets the same; a body comes with `cerne show <id>` |
| Session start (hooks) | A short block of workflow rules and the board of work in progress | Injected automatically by the hooks `cerne init` installs |

Measured with `cerne savings` on this repository on 2026-11-16, when its backend held 459 features (439 of them done):

| | Entities | ~Tokens |
|---|---:|---:|
| Everything in the backend, all states | 663 | 2,193,000 |
| Projected into `.docs/` | 206 | 79,000 |

96.4% of the stored documentation stays out of the projection, and none of it is lost. Two caveats. Token figures are a bytes/4 estimate, not a tokenizer count. And the projected figure counts entity documents only, not the generated `CONTEXT.md`, which was about 100 KB here on the same day, mostly one roster line per feature; the map now lists only what is live, within 16 KB, and `cerne savings` prints its size. It is what the projection makes available, not what a session loads. Run `cerne savings` on your own project to get your numbers.

## The lifecycle, and where the human decides

A feature moves `candidate → approved → in_development → implemented → done`, or leaves as `rejected` or `superseded`. Each step has a gate: `approve` needs a real spec, `start` a real plan, `complete` a real result. Epics, tasks and bug reports share the same lifecycle.

Two steps are human acts by default: **approving** the spec, before any code is written, and **accepting** the result, after it is built. The hooks mark agent sessions with `CERNE_ACTOR=agent`, and cerne refuses those two transitions from such a session unless the project's `.cernerc` sets them to `auto`. In the dashboard, each is one click.

The agent does the volume: the spec, the plan, the code, the evidence. You keep the two decisions that matter, what gets built and whether it is good enough, at the points where your judgment is cheapest and counts most: a page to approve before the build, and evidence to read after it.

| | You, in the browser (`cerne ui`) | Your agent, in the terminal |
|---|---|---|
| **Starting work** | Describe a feature, or read the spec the agent drafted | Registers the feature and writes its spec |
| **The gate in** | **Approve** the spec. The agent cannot | Waits for your approval, then plans and builds |
| **While it runs** | Watch the board move; see what each agent is on | Moves the feature through the lifecycle as it works |
| **The gate out** | Read the result and its evidence, then **Accept** | Writes the result, with evidence for each acceptance criterion |
| **Later** | Search why something was decided or rejected | Reads only what is current, and searches history when it needs the why |

An optional quality loop, the **Gauntlet**, goes further: the spec must carry a literal bar line (`Bar:`) that the delivery is measured against, and the result must quote a judge's verdict against that bar. New projects start with it off; turn it on in the dashboard settings or with `cerne settings set gates.gauntlet on --scope project`.

![A feature page: the spec the agent wrote, its state, and the Accept button reserved for a human](../assets/ui-feature.png)

## Decisions, conventions and project knowledge

Features are one kind of entity. The others carry what a project knows, each with its own lifecycle:

- **Decisions (ADRs).** Active until superseded by another decision (`cerne decision supersede --by D-…`) or retired with a reason. Only active decisions are projected. `cerne lint` flags documents that still point at a superseded decision, and decisions nobody has reviewed for a while (`cerne decision keep` records that one still holds).
- **Notes.** Durable facts and gotchas an agent or a person learned. A note tagged with the reserved `convention` component is prescriptive ("how we build forms here") and has its own view in the dashboard: this is where shared conventions live, so every agent reads the same ones.
- **Runbooks.** Operational procedures: deploys, migrations, environment access.
- **References.** External articles, docs or specs registered as provenance (`cerne reference new "<title>" --url <url> --informs F-…,D-…`). Their content is indexed, so `cerne ask` can cite them, and `cerne lint` flags a feature or decision that cites an external URL with no reference behind it.
- **Errata.** A correction appended to a concluded feature or decision, without rewriting its history.

The `cerne-self-learning` skill tells the agent to file a lesson the project should keep (a hard-won fix, a multi-step procedure) as a note or runbook in the backend rather than in its local memory, so the next session (another agent, another machine, another tool) starts with it.

## How agents plug in

The agent works through the CLI; its read commands take `--json`. `cerne init` installs what teaches it the workflow:

- **Skills.** `cerne-authoring` covers the lifecycle mechanics: which command to run, which gate comes next, what never to do (approve its own spec, hand-edit `CONTEXT.md`). `cerne-self-learning` covers the knowledge capture above.
- **Hooks.** At session start, the workflow rules and the work in progress. After a command runs, a reminder to register an external source. At the end of a turn, a closeout check. Before context compaction, a handoff code so the next session can resume. Plus an optional gate that denies file edits until the session has registered what it is working on.
- **Coordination.** Work entries (`W-`) show who is on what; handoffs (`HO-`) pass a task between sessions with one code; `feature new` and `work start` refuse a title close to one already in flight.

Agents without a shell read the project and record what they learn through the [MCP server](../how-to/mcp.md).

## Compared with other approaches

| | Knows the state of work | Versioned with the code | Agent reads only what is current |
|---|:---:|:---:|:---:|
| Issue tracker (Jira, Linear) | yes | no | no |
| Docs-as-code (markdown, ADR folders) | no | yes | no |
| RAG over your docs | no | no | no: retrieval ranks by similarity, not by whether a text still holds |
| **cerne** | **yes** | **yes** (`docs.lock` pins a snapshot per commit) | **yes** |

The idea is close to Karpathy's [LLM Wiki](https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f), with one difference: the lifecycle is data, so staleness is checked by a deterministic lint instead of a model's judgment.

## Why a separate repository

Documentation does not always belong to one version of the code, and it does not have to follow the code's lifecycle. A product with several branches in production shares the same decisions, conventions and most of its features; copying them into each branch is how documents start to contradict each other. With one documentation repository, every branch shares the same base, the `docs.lock` in each branch records which snapshot that code goes with (so a checkout from last year reads last year's docs), and a document that applies to only one version can carry a tag or a module.
