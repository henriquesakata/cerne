# What reaches an agent, and how

[Documentation map](../../README.md#where-to-start)

What each layer of cerne holds, how an agent gets it, and who does what at each step of a feature. Why the layers are kept apart: [How it works](../explanation/how-it-works.md).

## Layers

| Layer | What it holds | How the agent gets it |
|---|---|---|
| Backend | Everything ever written, in every state | Never automatically. On demand, through `cerne search`, `cerne ask` and `cerne show <id>` |
| `.docs/` | The current state only | Files on disk. The installed skill tells the agent to start with `cerne next` and keeps `CONTEXT.md` as the map of what is live, read when it needs the map |
| Task package | One task's document, its epic and what informs it: the linked notes and decisions with their body, the rest as id, title and gist | `cerne context <id>` on demand. Starting a task (`cerne feature start`, `cerne work start --ref`, `cerne handoff take`) prints the index of the notes that inform it and that command, and a subagent of the session gets the same; a body comes with `cerne show <id>` |
| Session start (hooks) | A short block of workflow rules and the board of work in progress | Injected automatically by the hooks `cerne init` installs |

## The projection, measured

Measured with `cerne savings` on this repository on 2026-11-16, when its backend held 459 features (439 of them done):

| | Entities | ~Tokens |
|---|---:|---:|
| Everything in the backend, all states | 663 | 2,193,000 |
| Projected into `.docs/` | 206 | 79,000 |

- 96.4% of the stored documentation stays out of the projection.
- Token figures are a bytes/4 estimate, not a tokenizer count.
- The projected figure counts entity documents only, not the generated `CONTEXT.md`. That file was about 100 KB here on the same day, mostly one roster line per feature. The map now lists only what is live, within 16 KB, and `cerne savings` prints its size.
- `cerne savings` on your own project prints your numbers.

## Who does what

| | You, in the browser (`cerne ui`) | Your agent, in the terminal |
|---|---|---|
| **Starting work** | Describe a feature, or read the spec the agent drafted | Registers the feature and writes its spec |
| **The gate in** | **Approve** the spec. The agent cannot | Waits for your approval, then plans and builds |
| **While it runs** | Watch the board move; see what each agent is on | Moves the feature through the lifecycle as it works |
| **The gate out** | Read the result and its evidence, then **Accept** | Writes the result, with evidence for each acceptance criterion |
| **Later** | Search why something was decided or rejected | Reads only what is current, and searches history when it needs the why |
