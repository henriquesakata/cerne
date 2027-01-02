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

Keeping history does not mean the agent reads it. On this repository, on 2026-11-16, 96.4% of the stored documentation stayed out of the projection, and none of it was lost: it stays one search away. That share is what the projection makes available, not what a session loads. What reaches an agent from each layer, the figures and how they were measured are in [What reaches an agent, and how](../reference/layers-and-roles.md).

## The lifecycle, and where the human decides

A feature moves `candidate → approved → in_development → implemented → done`, or leaves as `rejected` or `superseded`. Each step has a gate: `approve` needs a real spec, `start` a real plan when the card needs one (see [gated transitions](../reference/gated-transitions.md)), `complete` a real result. Epics, tasks and bug reports share the same lifecycle.

**Accepting** the result, after it is built, is a human act by default. **Approving** the spec, before any code is written, is by default the spec review's (`gates.approve = "review"`): a critic with a fresh context reads the spec, and when it finds nothing to change on a card a person asked for, and answers that the change can be undone and is not structural, the card is approved. A change that cannot be undone or that changes the architecture, an agent's own idea and a card on hold wait for a person, and `"human"` keeps every approval a person's. The hooks mark agent sessions with `CERNE_ACTOR=agent`, and cerne refuses those two transitions from such a session unless the project's `.cernerc` sets them to `auto`. In the dashboard, each is one click.

The agent does the volume: the spec, the plan, the code, the evidence. You keep the two decisions that matter, what gets built and whether it is good enough, at the points where your judgment is cheapest and counts most: a page to approve before the build, and evidence to read after it.

What each side does at each step is in [What reaches an agent, and how](../reference/layers-and-roles.md#who-does-what).

The Gauntlet, an optional quality loop, is in [The Gauntlet](the-gauntlet.md).

![A feature page: the spec the agent wrote, its state, and the Accept button reserved for a human](../assets/ui-feature.png)

### What the dashboard looks like

The dashboard (`cerne ui`) is where you take those two decisions. It shows what is waiting on you, the kanban board, and each feature's page with its spec and the Accept button:

![The cerne web UI: a dashboard of what is waiting on you, the kanban board, and a feature page with its spec and the Accept button](../assets/ui-tour.gif)

![The kanban board: every feature in its state, epics and tags](../assets/ui-kanban.png)

These screenshots come from the [demo project](../../examples/demo/README.md), which you can [run yourself](../how-to/see-it-running.md). On video: [How an AI agent with no memory got the project's knowledge when it needed it](https://youtu.be/rcdyl7iiaMU), on the [cerne YouTube channel](https://www.youtube.com/@usecerne).

## Decisions, conventions and project knowledge

Features are one kind of entity. The others carry what a project knows, each with its own lifecycle:

- **Decisions (ADRs).** Active until superseded by another decision (`cerne decision supersede --by D-…`) or retired with a reason. Only active decisions are projected. `cerne lint` flags documents that still point at a superseded decision, and decisions nobody has reviewed for a while (`cerne decision keep` records that one still holds).
- **Notes.** Durable facts and gotchas an agent or a person learned. A note tagged with the reserved `convention` component is prescriptive ("how we build forms here") and has its own view in the dashboard: this is where shared conventions live, so every agent reads the same ones.
- **Runbooks.** Operational procedures: deploys, migrations, environment access.
- **References.** External articles, docs or specs registered as provenance (`cerne reference new "<title>" --url <url> --informs F-…,D-…`). Their content is indexed, so `cerne ask` can cite them, and `cerne lint` flags a feature or decision that cites an external URL with no reference behind it.
- **Errata.** A correction appended to a concluded feature or decision, without rewriting its history.

The `cerne-authoring` skill tells the agent to file a lesson the project should keep (a hard-won fix, a multi-step procedure) as a note or runbook in the backend rather than in its local memory, so the next session (another agent, another machine, another tool) starts with it.

## How agents plug in

The agent works through the CLI; its read commands take `--json`. `cerne init` installs what teaches it the workflow:

- **Skills.** `cerne-authoring` covers the lifecycle mechanics: which command to run, which gate comes next, what never to do (approve its own spec, hand-edit `CONTEXT.md`). It also covers the knowledge capture above.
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
