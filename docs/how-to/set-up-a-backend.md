# Set up a backend

[Documentation map](../../README.md#where-to-start)

The backend is the git repository where a project's documentation lives (JSON, markdown and the event history). Without one, `cerne init` creates a local backend on your machine, which is enough to try cerne: see [Start a project](start-a-project.md). For a team, or to keep the documentation on a server, give the project a remote backend:

1. Create an empty private repository on GitHub or GitLab, or on a git server you host.
2. Make sure cerne can authenticate to it, with one of the two:
   - **SSH** (`git@github.com:you/my-project-docs.git`): cerne uses your SSH agent, or your key files (`~/.ssh/id_ed25519`, `id_rsa` or `id_ecdsa`). Check that `ssh -T git@github.com` works. For a passphrase-protected key, load it into the agent first with `ssh-add`.
   - **HTTPS** (`https://…`): export a token in `CERNE_GIT_TOKEN`, and the user in `CERNE_GIT_USER` if the host requires it.
3. Inside your project's repository, start the project on that backend:

   ```bash
   cerne init --backend git@github.com:you/my-project-docs.git --name my-project
   ```

To move a project that already has a local backend, create an empty repository (no README, no license) and run `cerne backend move <url>` in the project: it pushes every branch and tag, points the cache clone, `.cernerc` and `docs.lock` at the URL and keeps the old folder. Then commit `.cernerc` and `docs.lock` ([What init writes](../reference/what-init-writes.md) lists what else a project commits). `cerne next` warns while the backend is a local folder with no remote.
