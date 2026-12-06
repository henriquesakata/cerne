# Set up a backend

[Documentation map](../../README.md#where-to-start)

- **A git repository to be the *backend*** (optional: without one, `cerne init` creates a local one): this is where the documentation lives (JSON + markdown + event history). Create an empty private repo on GitHub/GitLab. Authentication:
  - **SSH** (`git@github.com:you/my-project-docs.git`): uses your SSH agent, or your key files (`~/.ssh/id_ed25519`, `id_rsa` or `id_ecdsa`). Check that `ssh -T git@github.com` works. For a passphrase-protected key, load it into the agent first with `ssh-add`.
  - **HTTPS** (`https://…`): export a token in `CERNE_GIT_TOKEN` (and the user in `CERNE_GIT_USER`, if the host requires it).
  - **Just trying it out?** Skip the backend: `cerne init --name my-project` creates a local one for you (see [Start a project](start-a-project.md)).
