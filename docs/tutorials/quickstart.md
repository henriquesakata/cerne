# Quickstart

[Documentation map](../../README.md#where-to-start)

Watch it on video: [How to start using cerne with your AI agent](https://youtu.be/ItOu9dL_bYQ).

Install with Homebrew (macOS or Linux):

```bash
brew install henriquesakata/tap/cerne
```

Or with the install script, on macOS or Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/henriquesakata/cerne/main/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/henriquesakata/cerne/main/install.ps1 | iex
```

The scripts download the latest release for your machine, verify its SHA-256 and install it without admin rights. To install by hand or with Go, or to verify a release's provenance, see [Installing cerne](../../INSTALL.md).

Then, inside your project's git repository (with no `--backend`, `init` creates a local backend for you):

<!-- quickstart -->
```bash
cerne init --name my-project
cerne ui        # your dashboard, at http://localhost:7717
```

Commit the files `init` wrote at the root (`.cernerc`, `docs.lock`, `.gitattributes`, `.gitignore`), plus `.claude/settings.json` and `.claude/hooks/` so your teammates' Claude Code gets the same hooks (`.claude/skills/` can stay out of git: `cerne skill install` recreates it). For a team, pass `--backend` an empty private repository on GitHub or GitLab instead; `init` prints how to move a local backend to a remote later. Documents are scaffolded in English; add `--docs-language pt-BR` for Portuguese.

Now open your agent in the project and ask for something: *"add sign in with Google"*. It registers the feature and drafts the spec, and the card shows up on your board, waiting for your approval. Claude Code picks up everything `init` installed; for the other agents, see [Connect your agents](../how-to/connect-agents.md). What to do in your first week, from the first spec to the daily routine: [first-week guide](../first-week.md).

You do not type the commands below. This is your agent's shell: what it runs when you ask for a feature, and what it reads after you reject one. The rejected feature leaves its context and stays one search away.

![The agent's shell: it registers two features, rejects one six months later, and from then on reads only the current state while the rejected one stays searchable](../assets/demo.gif)

<details>
<summary>Prefer the terminal, or working without an agent? The same flow by hand.</summary>

```bash
cerne feature new "Sign in with Google" --context "Users asked for social login."
cerne pull      # materializes the current state into .docs/
# edit .docs/current/features/F-0001-…/spec.md, then:
cerne push      # sends your edits back to the backend
cerne status    # features grouped by state
cerne search google   # history stays searchable
```

Every command is there for you too: nothing the agent does is hidden or out of reach. All commands: `cerne --help`.

</details>
