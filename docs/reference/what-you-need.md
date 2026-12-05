# What you need

[Documentation map](../../README.md#where-to-start)

- **git**: recommended. Without it cerne still works, falling back to a built-in Git implementation that is much slower.
- **A git repository to be the *backend*** (optional: without one, `cerne init` creates a local one): this is where the documentation lives (JSON + markdown + event history). Create an empty private repo on GitHub/GitLab. Authentication:
  - **SSH** (`git@github.com:you/my-project-docs.git`): uses your SSH agent, or your key files (`~/.ssh/id_ed25519`, `id_rsa` or `id_ecdsa`). Check that `ssh -T git@github.com` works. For a passphrase-protected key, load it into the agent first with `ssh-add`.
  - **HTTPS** (`https://…`): export a token in `CERNE_GIT_TOKEN` (and the user in `CERNE_GIT_USER`, if the host requires it).
  - **Just trying it out?** Skip the backend: `cerne init --name my-project` creates a local one for you (see [Installing cerne](../../INSTALL.md#4-getting-started)).
- **An AI agent** (optional, recommended): cerne is built to work alongside one. `init` installs the skills and hooks that teach Claude Code to use cerne, and delivers the authoring guide to the other agents it detects: Cursor, Codex CLI, Gemini CLI and GitHub Copilot (see [Connect your agents](../how-to/connect-agents.md)). Claude Code is the one used extensively; Cursor has had light use, Codex CLI is in early testing, GitHub Copilot is verified on the Copilot CLI only (VS Code agent mode and the cloud agent are not verified, and it has had little real-project use), and Gemini CLI has not been tested yet.
