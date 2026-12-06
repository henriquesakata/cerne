# See it running

[Documentation map](../../README.md#where-to-start)

An empty project does not show what cerne is for. `cerne demo` builds a fictional one with a realistic history (features in every state, a rejected proposal, a superseded decision, an epic) from documents embedded in the binary: no clone, no network, a few seconds, on macOS, Linux and Windows.

1. Build the demo project and open its dashboard:

   ```bash
   cerne demo
   cd cerne-demo/taskflow && cerne ui
   ```

2. Follow what to try in [examples/demo](../../examples/demo/README.md).

On a cerne older than v0.13.0, which added `cerne demo`, build it from a clone instead: `git clone https://github.com/henriquesakata/cerne && sh cerne/examples/demo/seed.sh`.

Screenshots and a video of the dashboard are in [How it works](../explanation/how-it-works.md#what-the-dashboard-looks-like).
