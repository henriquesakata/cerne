<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo/cerne-mark-dark.svg">
    <img alt="cerne's mark: the cross-section of a tree trunk, with the heartwood filled in" src="docs/assets/logo/cerne-mark-light.svg" width="96" height="96">
  </picture>
</p>

<h1 align="center">cerne</h1>

<p align="center">
  <strong>A knowledge base for AI agents.</strong><br>
  Agents record and read features, decisions and what they learned, as versioned data in a git repository you choose.<br>
  They read only what is current. You approve the spec and accept the result.
</p>

<p align="center">
  Single Go binary · runs locally · no account, no SaaS, no telemetry · Apache 2.0
</p>

<p align="center">
  <a href="https://github.com/henriquesakata/cerne/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/henriquesakata/cerne"></a>
  <a href="https://github.com/henriquesakata/cerne/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/henriquesakata/cerne/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache 2.0" src="https://img.shields.io/badge/license-Apache%202.0-blue"></a>
  <img alt="Platforms: macOS, Linux, Windows" src="https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey">
</p>

<p align="center">
  <a href="#where-to-start">Where to start</a> ·
  <a href="docs/explanation/the-problem.md">Problem</a> ·
  <a href="docs/explanation/how-it-works.md">How it works</a> ·
  <a href="#quickstart">Quickstart</a> ·
  <a href="docs/reference/capabilities.md">Capabilities</a> ·
  <a href="docs/how-to/connect-agents.md">Agents</a> ·
  <a href="docs/reference/where-your-data-goes.md">Your data</a> ·
  <a href="docs/explanation/what-cerne-does-not-do.md">What it does not do</a> ·
  <a href="docs/reference/status-and-limitations.md">Status</a> ·
  <a href="INSTALL.md">Install guide</a>
</p>

<p align="center">
  New to cerne? Watch <a href="https://youtu.be/aQbZYMN4B64">Stop re-explaining your project to your AI agent</a> (4 min).
</p>

![cerne's own dashboard: features by state, a calendar of project activity, open lint debts and the corpus reduction: the share of the documentation the agent does not have to search](docs/assets/ui-dashboard.png)

*cerne's own dashboard, captured in November 2026 when the project had 403 features. cerne is developed with cerne, and the open lint debts on screen are real. The figures [in How it works](docs/explanation/how-it-works.md) were measured later, on 2026-11-16.*

What sets cerne apart from a wiki, an agent memory or a documentation generator is that the work itself has a lifecycle: a feature moves from `candidate` to `done` only through gated commands, a decision is superseded instead of rewritten, and every transition is an event in git. Because state is data rather than prose, cerne can hand the agent a projection of what is true today, check the documentation for staleness without an LLM, and refuse an agent session that tries to approve its own spec.

## Where to start

cerne's documentation is sorted by what you are trying to do.

| | When you want to | Go to |
|---|---|---|
| **Learn** | follow a first run from zero | [Quickstart](#quickstart), [Your first week with cerne](docs/first-week.md), [See it running](docs/explanation/see-it-running.md), [`cerne demo`](examples/demo/README.md) |
| **Do** | get one task done | [Installing cerne](INSTALL.md), [Start a project](docs/how-to/start-a-project.md), [Already have a project?](docs/how-to/existing-project.md), [A project without code](docs/how-to/project-without-code.md), [Agents without a shell: MCP](docs/how-to/mcp.md), [Connect your agents](docs/how-to/connect-agents.md), [Create and work the backlog](docs/how-to/work-the-backlog.md), [The daily routine](docs/how-to/daily-routine.md), [Search, and when to compile the wiki](docs/how-to/search-and-compile.md), [Set up a backend](docs/how-to/set-up-a-backend.md), [Keep your data on your network](docs/how-to/keep-data-on-your-network.md) |
| **Look up** | check a fact | [Capabilities](docs/reference/capabilities.md), [Architecture](docs/reference/architecture.md), [Where your data goes](docs/reference/where-your-data-goes.md), [Status and limitations](docs/reference/status-and-limitations.md), [Agent integrations](docs/reference/agent-integrations.md), [MCP tools](docs/reference/mcp-tools.md), [Which file to download](docs/reference/which-file-to-download.md), [What you need](docs/reference/what-you-need.md), [Provider parity matrix](docs/provider-parity.md) |
| **Understand** | see why it is built this way | [The problem](docs/explanation/the-problem.md), [How it works](docs/explanation/how-it-works.md), [The Gauntlet](docs/explanation/the-gauntlet.md), [Gated transitions](docs/explanation/gated-transitions.md), [No hosted service](docs/explanation/no-hosted-service.md), [Agent sandboxes](docs/explanation/agent-sandboxes.md), [What cerne does not do](docs/explanation/what-cerne-does-not-do.md) |

## The problem

What goes wrong when agents work on a codebase for months, and how cerne answers it: [The problem](docs/explanation/the-problem.md).

## How it works

How cerne works, in layers: [How it works](docs/explanation/how-it-works.md).

### History, state and context are kept apart

See [History, state and context are kept apart](docs/explanation/how-it-works.md#history-state-and-context-are-kept-apart).

### The lifecycle, and where the human decides

See [The lifecycle, and where the human decides](docs/explanation/how-it-works.md#the-lifecycle-and-where-the-human-decides).

### Decisions, conventions and project knowledge

See [Decisions, conventions and project knowledge](docs/explanation/how-it-works.md#decisions-conventions-and-project-knowledge).

### How agents plug in

See [How agents plug in](docs/explanation/how-it-works.md#how-agents-plug-in).

### Compared with other approaches

See [Compared with other approaches](docs/explanation/how-it-works.md#compared-with-other-approaches).

### Why a separate repository

See [Why a separate repository](docs/explanation/how-it-works.md#why-a-separate-repository).

## See it running

A video, screenshots and the demo project: [See it running](docs/explanation/see-it-running.md).

## Quickstart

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

The scripts download the latest release for your machine, verify its SHA-256 and install it without admin rights. To install by hand or with Go, or to verify a release's provenance, see [Installing cerne](INSTALL.md).

Then, inside your project's git repository (with no `--backend`, `init` creates a local backend for you):

<!-- quickstart -->
```bash
cerne init --name my-project
cerne ui        # your dashboard, at http://localhost:7717
```

Commit the files `init` wrote at the root (`.cernerc`, `docs.lock`, `.gitattributes`, `.gitignore`), plus `.claude/settings.json` and `.claude/hooks/` so your teammates' Claude Code gets the same hooks (`.claude/skills/` can stay out of git: `cerne skill install` recreates it). For a team, pass `--backend` an empty private repository on GitHub or GitLab instead; `init` prints how to move a local backend to a remote later. Documents are scaffolded in English; add `--docs-language pt-BR` for Portuguese.

Now open your agent in the project and ask for something: *"add sign in with Google"*. It registers the feature and drafts the spec, and the card shows up on your board, waiting for your approval. Claude Code picks up everything `init` installed; for the other agents, see [Connect your agents](docs/how-to/connect-agents.md). What to do in your first week, from the first spec to the daily routine: [first-week guide](docs/first-week.md).

You do not type the commands below. This is your agent's shell: what it runs when you ask for a feature, and what it reads after you reject one. The rejected feature leaves its context and stays one search away.

![The agent's shell: it registers two features, rejects one six months later, and from then on reads only the current state while the rejected one stays searchable](docs/assets/demo.gif)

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

### Already have a project?

Bring existing documentation in: [Already have a project?](docs/how-to/existing-project.md).

### A project without code

Use cerne for research, articles and videos: [A project without code](docs/how-to/project-without-code.md).

### Agents without a shell: MCP

Serve the project to an MCP client: [Agents without a shell: MCP](docs/how-to/mcp.md).

## Capabilities

What cerne does, by area: [Capabilities](docs/reference/capabilities.md).

## Agent integrations

The agents cerne integrates with, and what each receives: [Agent integrations](docs/reference/agent-integrations.md).

### Claude Code plugin

Install cerne as a Claude Code plugin: [Claude Code plugin](docs/how-to/connect-agents.md#claude-code-plugin).

## Architecture

How cerne is built: [Architecture](docs/reference/architecture.md).

## Where your data goes

What leaves your machine, and where it goes: [Where your data goes](docs/reference/where-your-data-goes.md).

## What cerne does not do

What cerne leaves out, by design and as gaps: [What cerne does not do](docs/explanation/what-cerne-does-not-do.md).

## Status and limitations

The state of the project, what is most exercised and the known limitations: [Status and limitations](docs/reference/status-and-limitations.md).

## Contributing

Questions and ideas go to [Discussions](https://github.com/henriquesakata/cerne/discussions). To contribute code, start with [CONTRIBUTING.md](CONTRIBUTING.md). Security problems: see [SECURITY.md](SECURITY.md).

## The name

*Cerne* is Portuguese for heartwood: the hard core at the center of a tree, the part that stays while the tree grows.

## License

[Apache License 2.0](LICENSE).
