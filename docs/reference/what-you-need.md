# What you need

[Documentation map](../../README.md#where-to-start)

What cerne uses on your machine besides its own binary. Only the binary is required; how to install it is in [Installing cerne](../../INSTALL.md).

- **git**: recommended. Without it cerne still works, falling back to a built-in Git implementation that is much slower.
- **A git repository to be the *backend*** (optional: without one, `cerne init` creates a local one): see [Set up a backend](../how-to/set-up-a-backend.md).
- **An AI agent** (optional, recommended): cerne is built to work alongside one. `init` installs the skills and hooks that teach Claude Code to use cerne, and delivers the authoring guide to the other agents it detects: Cursor, Codex CLI, Gemini CLI, GitHub Copilot and Droid (see [Connect your agents](../how-to/connect-agents.md)). Claude Code is the one used extensively; Cursor has had light use, Codex CLI was measured on `codex exec` and the app-server without a model, never on the TUI (versions and dates in the [provider parity matrix](../provider-parity.md)), GitHub Copilot was measured on the CLI, VS Code, the app and the cloud agent (versions and dates in the [provider parity matrix](../provider-parity.md); it has had little real-project use), and Gemini CLI and Droid have not been tested yet.
