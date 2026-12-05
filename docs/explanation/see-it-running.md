# See it running

[Documentation map](../../README.md#where-to-start)

Watch it on video: [How an AI agent with no memory got the project's knowledge when it needed it](https://youtu.be/rcdyl7iiaMU), on the [cerne YouTube channel](https://www.youtube.com/@usecerne).

![The cerne web UI: a dashboard of what is waiting on you, the kanban board, and a feature page with its spec and the Accept button](../assets/ui-tour.gif)

![The kanban board: every feature in its state, epics and tags](../assets/ui-kanban.png)

Apart from [the dashboard](../../README.md) at the top of the README, the screenshots are from the [demo project](../../examples/demo/README.md). An empty project does not show what cerne is for, so `cerne demo` builds a fictional one with a realistic history (features in every state, a rejected proposal, a superseded decision, an epic) from documents embedded in the binary: no clone, no network, a few seconds, on macOS, Linux and Windows.

```bash
cerne demo
cd cerne-demo/taskflow && cerne ui
```

What is in it and what to try: [examples/demo](../../examples/demo/README.md). On a cerne older than v0.13.0, which added `cerne demo`, the clone still works: `git clone https://github.com/henriquesakata/cerne && sh cerne/examples/demo/seed.sh`.
