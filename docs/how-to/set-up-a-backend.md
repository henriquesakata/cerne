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

To move a project that already has a local backend, `init` printed the steps when it created it: push the local backend to the new repository with `git -C <local backend> push --mirror <url>`, set `backend = "<url>"` in `.cernerc`, then delete the cached clone folder it named, which still points at the local one.
