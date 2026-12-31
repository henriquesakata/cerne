# Quickstart

[Documentation map](../../README.md#where-to-start)

In this tutorial you install cerne, start it in a project of yours and ask your agent for a first feature. You need a project in a git repository and, to get the most from it, an AI agent such as Claude Code. Watch it on video: [How to start using cerne with your AI agent](https://youtu.be/ItOu9dL_bYQ).

## 1. Install cerne

Follow [Installing cerne](../../INSTALL.md) for your system. Come back here when `cerne --version` prints a version.

## 2. Start cerne in your project

Inside your project's git repository:

<!-- quickstart -->
```bash
cerne init --name my-project
cerne ui        # your dashboard, at http://localhost:7717
```

`init` creates a local backend for the documentation and connects the agents it finds (Claude Code when it finds none). Commit what it wrote:

<!-- quickstart -->
```bash
git add .cernerc docs.lock .gitattributes .gitignore .claude/settings.json .claude/hooks
git commit -m "chore: adopt cerne"
```

What each of those files is, and what can stay out of git: [What init writes](../reference/what-init-writes.md#what-to-commit).

## 3. Ask your agent for a feature

Open your agent in the project and ask for something: *"add sign in with Google"*. It registers the feature and drafts the spec, and the card shows up on your board. Claude Code picks up everything `init` installed; for the other agents, see [Connect your agents](../how-to/connect-agents.md).

The animation below is your agent's shell, not yours: what it runs when you ask for a feature, and what it reads after you reject one. The rejected feature leaves its context and stays one search away.

![The agent's shell: it registers two features, rejects one six months later, and from then on reads only the current state while the rejected one stays searchable](../assets/demo.gif)

## 4. Approve the spec

Open the dashboard at http://localhost:7717, go to the Kanban and open the new card. Read the spec the agent wrote. By default another agent, a critic that did not write it, reads it too and approves it when it finds nothing to change, so the card may already be approved. If it is not, click **Approve** yourself. Once the card is approved, your agent can plan and build it.

To keep every approval yours: `cerne settings set gates.approve human --scope project`.

## Next

Follow [Your first week with cerne](../first-week.md): the review of the delivery, the backlog and the daily routine. To run the same flow by hand, without an agent, see [Start a project](../how-to/start-a-project.md).
