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
  They read only what is current. A critic or you approve the spec; you accept the result.<br>
  cerne learns from use: each delivered feature says which notes helped, and cerne adjusts what it shows. You approve any change to when a note appears.
</p>

<p align="center">
  Single Go binary · runs locally · no account, no SaaS, no usage telemetry · Apache 2.0
</p>

<p align="center">
  <a href="https://github.com/henriquesakata/cerne/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/henriquesakata/cerne"></a>
  <a href="https://github.com/henriquesakata/cerne/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/henriquesakata/cerne/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache 2.0" src="https://img.shields.io/badge/license-Apache%202.0-blue"></a>
  <img alt="Platforms: macOS, Linux, Windows" src="https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey">
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#the-problem">Problem</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#see-it-running">See it running</a> ·
  <a href="#quickstart">Quickstart</a> ·
  <a href="#where-to-start">Where to start</a> ·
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

*cerne's own dashboard, captured in November 2026 when the project had 403 features. cerne is developed with cerne, and the open lint debts on screen are real. Measured later, on 2026-11-16, 96.4% of the documentation stored for this project stayed out of what its agents read by default, and stays searchable: [What reaches an agent, and how](docs/reference/layers-and-roles.md).*

What sets cerne apart from a wiki, an agent memory or a documentation generator is that the work itself has a lifecycle: a feature moves from `candidate` to `done` only through gated commands, a decision is superseded instead of rewritten, and every transition is an event in git. Because state is data rather than prose, cerne can hand the agent a projection of what is true today, check the documentation for staleness without an LLM, and refuse an agent session that tries to approve its own spec.

## The problem

**Without cerne**

- Documentation only grows, and nothing separates the spec that holds today from one rejected months ago.
- An agent gives every document it finds the same weight, and confidently builds on a decision that was replaced.
- Feature state lives in a "Status: WIP" line that goes stale.
- What an agent learned stays in its transcript, and the next session repeats the mistake.

**With cerne**

- Features, decisions and notes are data with a lifecycle, versioned in a git repository you choose.
- Agents read only what holds today. Rejected and superseded work stays one search away.
- The board shows what is in progress and which agent is on it, from the data instead of a status line.
- An agent records what it learned as a note, and the next session reads it, on any machine.

Why these failures keep coming back: [The problem](docs/explanation/the-problem.md).

## How it works

Each step of a feature has a gate: `approve` needs a real spec, not the empty template, `start` a real plan when the card needs one (a light feature does not, nor a standard one in a project that sets `gates.plan = advanced`), `complete` a real result. A feature can also leave as `rejected` or `superseded`, and its documents stay searchable. The agent does the volume: the spec, the plan, the code, the evidence. By default a spec you asked for is approved once a second agent, a critic that did not write it, reads it and finds nothing to change; an agent's own idea and a card you put on hold wait for you, and `gates.approve = "human"` keeps every approval yours. Accepting the result, after it is built, is yours. The hooks mark agent sessions, and cerne refuses the other steps from them. This keeps the agent from approving its own work; it is not access control.

```mermaid
%%{init: {"flowchart": {"rankSpacing": 30, "nodeSpacing": 20}}}%%
flowchart LR
    candidate -->|critic or you approve| approved
    approved --> in_development
    in_development --> implemented
    implemented -->|you accept| done
    linkStyle 0,3 stroke-width:3px
```

<p>
  <img alt="The kanban board: every feature in its state, epics and tags" src="docs/assets/ui-kanban.png" width="49%">
  <img alt="A feature page: the spec the agent wrote, its state, and the Accept button reserved for a human" src="docs/assets/ui-feature.png" width="49%">
</p>

The layers, the gates and how agents plug in: [How it works](docs/explanation/how-it-works.md).

### Compared with other approaches

| | Knows the state of work | Versioned with the code | Agent reads only what is current |
|---|:---:|:---:|:---:|
| Issue tracker (Jira, Linear) | yes | no | no |
| Docs-as-code (markdown, ADR folders) | no | yes | no |
| RAG over your docs | no | no | no: retrieval ranks by similarity, not by whether a text still holds |
| **cerne** | **yes** | **yes** (`docs.lock` pins a snapshot per commit) | **yes** |

How cerne relates to Karpathy's LLM Wiki, and why the documentation lives in a repository of its own: [How it works](docs/explanation/how-it-works.md#compared-with-other-approaches).

## See it running

You ask, and your agent runs cerne. A first feature, from the request to done:

```text
You:    Add sign in with Google.
Agent:  cerne next                       what is in flight, and what waits on you
        cerne context --about "how do we sign people in?"
                                         what the base already knows, before the spec
        cerne feature new "Sign in with Google" --file spec.md --on-behalf "Add sign in with Google."
                                         F-0012 lands on the board, with its spec and your words as the request
You:    (reads the spec on the board) Approve.   or a critic agent approves it first
Agent:  cerne feature start F-0012       with the plan
        ... builds it, opens the pull request ...
        cerne feature complete F-0012 --file result.md
                                         the result, with what the code does not tell
You:    (reads the result) Accept.       F-0012 is done
A week later, another agent:
Agent:  cerne context F-0012             the feature, with the decisions and notes behind it
```

Videos, screenshots and a demo project you can open: [See it running](docs/how-to/see-it-running.md).

## Quickstart

### Install

You need git. On macOS or Linux, with Homebrew:

```bash
brew install henriquesakata/tap/cerne
```

On macOS or Linux without Homebrew, the install script:

```bash
curl -fsSL https://raw.githubusercontent.com/henriquesakata/cerne/main/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/henriquesakata/cerne/main/install.ps1 | iex
```

Check that `cerne --version` answers. If the script printed a line to add to your shell profile, add it and open a new terminal. Scoop, installing by hand or with Go: [Installing cerne](INSTALL.md). To check a release's checksum and provenance before you run anything: [Verifying a release](INSTALL.md#verifying-a-release). Everything else cerne uses on your machine: [What you need](docs/reference/what-you-need.md).

### Update

Inside your project:

```bash
cerne update
```

It updates the binary the way you installed it and renews the hooks and the guide of the agents connected to the project. Outside a project, it updates the binary alone. `cerne update --check` shows first what is out of date, without changing anything. Then run `cerne update` again in each of your other projects. More: [Updating](INSTALL.md#updating).

### First run

Then, inside your project's git repository:

<!-- quickstart -->
```bash
cerne init --name my-project
cerne ui        # your dashboard, at http://localhost:7717
```

`init` sets up Claude Code; for the other agents, see [Connect your agents](docs/how-to/connect-agents.md). Then open your agent in the project and ask for a feature. The card shows up on your board with its spec, and a critic agent or you approve it.

What to commit after `init`, the other agents and the rest of a first run: [Quickstart](docs/tutorials/quickstart.md).

## Where to start

cerne's documentation is sorted by what you are trying to do.

| | When you want to | Go to |
|---|---|---|
| **Learn** | follow a first run from zero | [Quickstart](docs/tutorials/quickstart.md), [Your first week with cerne](docs/first-week.md) |
| **Do** | get one task done | [Installing cerne](INSTALL.md), [Start a project](docs/how-to/start-a-project.md), [Already have a project?](docs/how-to/existing-project.md), [A project without code](docs/how-to/project-without-code.md), [Agents without a shell: MCP](docs/how-to/mcp.md), [Connect your agents](docs/how-to/connect-agents.md), [Copilot as cerne's AI provider](docs/how-to/copilot-as-llm-provider.md), [Validate cerne on each Copilot surface](docs/how-to/validate-copilot-surfaces.md), [Agent sandboxes](docs/how-to/agent-sandboxes.md), [Create and work the backlog](docs/how-to/work-the-backlog.md), [The daily routine](docs/how-to/daily-routine.md), [Search, and when to compile the wiki](docs/how-to/search-and-compile.md), [Set up a backend](docs/how-to/set-up-a-backend.md), [Keep your data on your network](docs/how-to/keep-data-on-your-network.md), [See it running](docs/how-to/see-it-running.md) |
| **Look up** | check a fact | [Capabilities](docs/reference/capabilities.md), [Architecture](docs/reference/architecture.md), [Where your data goes](docs/reference/where-your-data-goes.md), [No hosted service](docs/reference/no-hosted-service.md), [Status and limitations](docs/reference/status-and-limitations.md), [Agent integrations](docs/reference/agent-integrations.md), [MCP tools](docs/reference/mcp-tools.md), [What reaches an agent, and how](docs/reference/layers-and-roles.md), [Gated transitions](docs/reference/gated-transitions.md), [What init writes](docs/reference/what-init-writes.md), [How compile picks a model](docs/reference/how-compile-picks-a-model.md), [Which file to download](docs/reference/which-file-to-download.md), [What each install method does](docs/reference/install-methods.md), [Kinds of card](docs/reference/kinds-of-card.md), [What you need](docs/reference/what-you-need.md), [Provider parity matrix](docs/provider-parity.md) |
| **Understand** | see why it is built this way | [The problem](docs/explanation/the-problem.md), [How it works](docs/explanation/how-it-works.md), [The Gauntlet](docs/explanation/the-gauntlet.md), [What cerne does not do](docs/explanation/what-cerne-does-not-do.md), [What the approve check looks at](docs/explanation/the-approve-check.md) |

## Contributing

Questions and ideas go to [Discussions](https://github.com/henriquesakata/cerne/discussions). To contribute code, start with [CONTRIBUTING.md](CONTRIBUTING.md). Security problems: see [SECURITY.md](SECURITY.md).

## The name

*Cerne* is Portuguese for heartwood: the hard core at the center of a tree, the part that stays while the tree grows.

## License

[Apache License 2.0](LICENSE).

<details>
<summary>Moved sections</summary>

### History, state and context are kept apart

See [History, state and context are kept apart](docs/explanation/how-it-works.md#history-state-and-context-are-kept-apart).

### The lifecycle, and where the human decides

See [The lifecycle, and where the human decides](docs/explanation/how-it-works.md#the-lifecycle-and-where-the-human-decides).

### Decisions, conventions and project knowledge

See [Decisions, conventions and project knowledge](docs/explanation/how-it-works.md#decisions-conventions-and-project-knowledge).

### How agents plug in

See [How agents plug in](docs/explanation/how-it-works.md#how-agents-plug-in).

### Why a separate repository

See [Why a separate repository](docs/explanation/how-it-works.md#why-a-separate-repository).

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

</details>
