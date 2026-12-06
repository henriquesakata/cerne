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
  Single Go binary · runs locally · no account, no SaaS, no usage telemetry · Apache 2.0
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
  <a href="docs/tutorials/quickstart.md">Quickstart</a> ·
  <a href="docs/reference/capabilities.md">Capabilities</a> ·
  <a href="docs/how-to/connect-agents.md">Agents</a> ·
  <a href="docs/reference/where-your-data-goes.md">Your data</a> ·
  <a href="docs/explanation/what-cerne-does-not-do.md">What it does not do</a> ·
  <a href="docs/how-to/see-it-running.md">See it running</a> ·
  <a href="docs/reference/status-and-limitations.md">Status</a> ·
  <a href="INSTALL.md">Install guide</a>
</p>

<p align="center">
  New to cerne? Watch <a href="https://youtu.be/aQbZYMN4B64">Stop re-explaining your project to your AI agent</a> (4 min).
</p>

![cerne's own dashboard: features by state, a calendar of project activity, open lint debts and the corpus reduction: the share of the documentation the agent does not have to search](docs/assets/ui-dashboard.png)

*cerne's own dashboard, captured in November 2026 when the project had 403 features. cerne is developed with cerne, and the open lint debts on screen are real. The figures [in What reaches an agent, and how](docs/reference/layers-and-roles.md) were measured later, on 2026-11-16.*

## Where to start

cerne's documentation is sorted by what you are trying to do.

| | When you want to | Go to |
|---|---|---|
| **Learn** | follow a first run from zero | [Quickstart](docs/tutorials/quickstart.md), [Your first week with cerne](docs/first-week.md) |
| **Do** | get one task done | [Installing cerne](INSTALL.md), [Start a project](docs/how-to/start-a-project.md), [Already have a project?](docs/how-to/existing-project.md), [A project without code](docs/how-to/project-without-code.md), [Agents without a shell: MCP](docs/how-to/mcp.md), [Connect your agents](docs/how-to/connect-agents.md), [Copilot as cerne's AI provider](docs/how-to/copilot-as-llm-provider.md), [Agent sandboxes](docs/how-to/agent-sandboxes.md), [Create and work the backlog](docs/how-to/work-the-backlog.md), [The daily routine](docs/how-to/daily-routine.md), [Search, and when to compile the wiki](docs/how-to/search-and-compile.md), [Set up a backend](docs/how-to/set-up-a-backend.md), [Keep your data on your network](docs/how-to/keep-data-on-your-network.md), [See it running](docs/how-to/see-it-running.md) |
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

A video, screenshots and the demo project: [See it running](docs/how-to/see-it-running.md).

## Quickstart

Install, `init`, `ui` and your first request: [Quickstart](docs/tutorials/quickstart.md).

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
